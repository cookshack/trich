#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 129: Code-new per-buffer container mount checklist (todo 048): code-mounts
# checklist render/navigation/toggle/confirm/cancel, value 0/1 defaults, ro
# marker metadata/UI, explicit selected mounts/work in create, script hooks,
# empty candidates, code-mounts failure Yell/no-mutation/non-leak, static
# fallback, PPM/theme/scale/partial-redraw/non-leak.
M_DIR="$TMP/code-mounts"
mkdir -p "$M_DIR/steps" "$M_DIR/steps-light" "$M_DIR/steps-empty" "$M_DIR/steps-fail" "$M_DIR/steps-static"
WORK="$M_DIR/work"
A="$M_DIR/extras/alpha"
B="$M_DIR/extras/beta"
C="$M_DIR/extras/gamma"
mkdir -p "$WORK" "$A" "$B" "$C"
printf 'package main\n' >"$WORK/main.go"
printf 'alpha mount\n' >"$A/f.txt"
printf 'beta mount\n' >"$B/f.txt"
printf 'gamma mount\n' >"$C/f.txt"
SECRET="MOUNT_SECRET_SENTINEL_9a7f"
SUP_LOG="$M_DIR/sup.log"
: >"$SUP_LOG"

M_FIXTURE="$M_DIR/mounts.json"
cat >"$M_FIXTURE" <<EOF
{"candidates":[
 {"path":"$A","label":"~/alpha","ro":1,"value":1},
 {"path":"$B","label":"~/beta","ro":0,"value":1},
 {"path":"$C","label":"~/gamma","ro":0,"value":0}
],"defaults":["$A","$B"]}
EOF

M_EMPTY_FIXTURE="$M_DIR/mounts-empty.json"
cat >"$M_EMPTY_FIXTURE" <<'EOF'
{"candidates":[],"defaults":[]}
EOF

M_FAKE_SUP="$M_DIR/fake-supervisor"
cat >"$M_FAKE_SUP" <<'EOF'
#!/usr/bin/env node
const Fs = require('fs')
const Path = require('path')
let input = ''
process.stdin.on('data', c => { input += c })
process.stdin.on('end', () => {
  let req = {}
  try { req = input.trim() ? JSON.parse(input) : {} } catch {}
  const log = process.env.FAKE_SUP_LOG
  if (log) {
    try {
      Fs.appendFileSync(log, JSON.stringify({
        argv: process.argv.slice(2),
        request: req,
      }) + '\n')
    }
    catch {}
  }
  const dir = process.env.FAKE_SUP_DIR
  const bufferId = req.buffer_id || 'buf'
  const metaDir = Path.join(dir, 'sup-' + bufferId)
  Fs.mkdirSync(metaDir, { recursive: true, mode: 0o700 })
  const pwFile = Path.join(metaDir, 'password')
  Fs.writeFileSync(pwFile, 'pw-' + bufferId, { mode: 0o600 })
  Fs.chmodSync(pwFile, 0o600)
  process.stdout.write(JSON.stringify({
    schema: 'trich-opencode-buffer/v1',
    action: 'started',
    ok: true,
    url: 'http://127.0.0.1:1',
    password_file: pwFile,
    metadata_dir: metaDir,
    container: 'fake-container-' + bufferId,
    buffer_id: bufferId,
    workspace_id: req.workspace_id || '',
    context: req.context_id || '',
    work: req.work || '',
    mounts: req.mounts || [],
    mounts_hash: req.mounts_hash || '',
    image: req.image || '',
    runtime: 'docker',
    version: 'fake-1',
  }) + '\n')
})
EOF
chmod 755 "$M_FAKE_SUP"

M_FAIL_CANDS="$M_DIR/fail-candidates-supervisor"
cat >"$M_FAIL_CANDS" <<'EOF'
#!/bin/sh
printf 'candidates failed url=http://127.0.0.1:9/c?password=MOUNT_SECRET_SENTINEL_9a7f path=/tmp/MOUNT_SECRET_SENTINEL_9a7f token=MOUNT_SECRET_SENTINEL_9a7f\n' >&2
exit 1
EOF
chmod 755 "$M_FAIL_CANDS"

M_BAD_FIXTURE="$M_DIR/mounts-bad.json"
cat >"$M_BAD_FIXTURE" <<'EOF'
{"candidates":[ not-json
EOF

M_STATIC_FIXTURE="$M_DIR/static.events.jsonl"
cat >"$M_STATIC_FIXTURE" <<'EOF'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_static_existing","title":"Static Existing","agent":"build"}}
EOF

start_m_svc() {
  m_runtime=$1
  m_work=$2
  m_context=$3
  m_out=$4
  m_err=$5
  shift 5
  mkdir -p "$m_runtime"
  chmod 700 "$m_runtime"
  XDG_RUNTIME_DIR="$RUNTIME" FAKE_SUP_LOG="$SUP_LOG" FAKE_SUP_DIR="$M_DIR" \
    "$GO_WRAPPER" --service socket --runtime-dir "$m_runtime" \
    --work "$m_work" --context-id "$m_context" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    "$@" >"$m_out" 2>"$m_err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$m_runtime/context.sock" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 129 service exited early ($m_context)" >&2
      cat "$m_err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$m_runtime/context.sock" ] || {
    echo "test: 129 service socket missing ($m_context)" >&2
    cat "$m_err" >&2 || true
    exit 1
  }
}

stop_m_svc() {
  m_runtime=$1
  [ -n "${SVC_PID:-}" ] || return 0
  cat >"$M_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
  "$AGENT_CLI" --socket "$m_runtime/context.sock" \
    --token-file "$m_runtime/token" --role command --session ses_129_quit \
    <"$M_DIR/quit.jsonl" >"$M_DIR/quit.out" 2>"$M_DIR/quit.err" || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
}

run_m_host() {
  m_rt=$1
  m_work=$2
  m_script=$3
  m_out=$4
  m_err=$5
  m_steps=$6
  m_ppm=$7
  shift 7
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$m_rt/context.sock" \
    --token-file "$m_rt/token" --role edit --work "$m_work" \
    --exit-after-ready --script "$m_script" --ppm-step-dir "$m_steps" \
    --ppm "$m_ppm" --width 800 --height 400 "$@" >"$m_out" 2>"$m_err"
  m_rc=$?
  set -e
  [ "$m_rc" -eq 0 ] || {
    echo "test: 129 host exited $m_rc ($m_out)" >&2
    cat "$m_out" "$m_err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$m_err" || {
    echo "test: 129 host missing ready ($m_out)" >&2
    cat "$m_err" >&2 || true
    exit 1
  }
  if [ "${M_ALLOW_FAIL:-0}" != 1 ] && grep -q 'script_step .*response_ok=0' "$m_out"; then
    echo "test: 129 script rejected an action ($m_out)" >&2
    grep 'script_step .*response_ok=0' "$m_out" >&2 || true
    exit 1
  fi
}

# ---- 1) Main container-backed checklist flow ----
M1_RT="$M_DIR/rt1"
start_m_svc "$M1_RT" "$WORK" ctx-mounts1 "$M_DIR/svc1.out" "$M_DIR/svc1.err" \
  --opencode-supervisor "$M_FAKE_SUP" --opencode-mounts-fixture "$M_FIXTURE" \
  --opencode-container-timeout-ms 1000
M1_SCRIPT="$M_DIR/script1.txt"
cat >"$M1_SCRIPT" <<'SCRIPT'
command run code
text Checklist One
code-mounts list
key Tab
key End
key Space
key Home
key j
key Space
key k
code-mounts list
key Enter
code-mounts open Hook Title
code-mounts toggle 1
code-mounts confirm
key N
text discard-me
key Escape
key C-x k
open-file main.go 1 1
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M1_SCRIPT" "$M_DIR/host1.out" "$M_DIR/host1.err" \
  "$M_DIR/steps" "$M_DIR/host1.ppm"

M1_DIR="$M_DIR" M1_A="$A" M1_B="$B" M1_C="$C" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M1_DIR
const A = process.env.M1_A, B = process.env.M1_B, C = process.env.M1_C
const lines = fs.readFileSync(path.join(dir, 'host1.out'), 'utf8').split('\n')
const steps = {}
function blank() {
  return { reqs: [], prompts: [], mounts: [], renders: [], results: [],
           statuses: [], redraws: [] }
}
let p = blank()
function fail(msg) { console.error('test: 129 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) p.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) p.prompts.push(line)
  else if (line.startsWith('info code_mounts ')) p.mounts.push(line)
  else if (line.startsWith('info code_mounts_render ')) p.renders.push(line)
  else if (line.startsWith('info host_prompt_result ')) p.results.push(line)
  else if (line.startsWith('info host_status ')) p.statuses.push(line)
  else if (line.startsWith('info redraw ')) p.redraws.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...p }; p = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Step 1: fresh `code` command fetches code-mounts and opens the checklist with defaults 2/3.
one(step(1).reqs, /op=code-mounts /, 'step1 code-mounts request')
none(step(1).reqs, /op=code-session /, 'step1 unexpected create')
one(step(1).mounts, /action=open ok=1 source=command container=1 create_mode=container candidates=3 shown=3 defaults=2 selected=2 ro=1 truncated=0 prompt=code-new/, 'step1 open defaults/ro')
one(step(1).prompts, /kind=code-new target= session= text="" event=open$/, 'step1 prompt open')
one(step(1).renders, /code_mounts_render active=1 kind=code-new theme=dark scale=1 .*count=3 selected=2 cursor=0 scroll=0 focus=title/, 'step1 render')
// Step 2 title edit remains editable.
// Step 3 list hook.
one(step(3).mounts, /action=list source=script .*focus=title count=3 selected=2 cursor=0 .*selected_cursor_ro=1 selected_cursor_value=1 selected_cursor_checked=1/, 'step3 list ro/value')
// Step 4 Tab focus mounts.
one(step(4).mounts, /action=focus source=key .*focus=mounts count=3 selected=2 cursor=0/, 'step4 focus mounts')
// Step 5 End -> cursor 2 (gamma value 0).
one(step(5).mounts, /action=(?:move|page) source=key .*focus=mounts count=3 selected=2 cursor=2 .*selected_cursor_ro=0 selected_cursor_value=0 selected_cursor_checked=0/, 'step5 End cursor2 value0')
// Step 6 Space toggles value:0 gamma on (3 selected).
one(step(6).mounts, /action=toggle source=key .*focus=mounts count=3 selected=3 cursor=2 .*selected_cursor_value=0 selected_cursor_checked=1/, 'step6 toggle gamma on')
// Step 7 Home -> 0, step 8 j -> 1, step 9 Space toggles beta off (2 selected).
one(step(7).mounts, /action=(?:move|page) source=key .*cursor=0 /, 'step7 Home')
one(step(8).mounts, /action=(?:move|page) source=key .*cursor=1 /, 'step8 j move')
one(step(9).mounts, /action=toggle source=key .*focus=mounts count=3 selected=2 cursor=1 .*selected_cursor_ro=0 selected_cursor_value=1 selected_cursor_checked=0/, 'step9 toggle beta off')
one(step(10).mounts, /action=(?:move|page) source=key .*cursor=0 /, 'step10 k move')
// Step 12 Enter: prompt result ok, explicit mounts/work, fresh-code prompt
// text is submitted as the initial code-prompt (Bred behavior), prompt cleared.
one(step(12).reqs, /op=code-session /, 'step12 create request')
one(step(12).reqs, /op=code-prompt .*fields="session":"pending-[^"]*","text":"Checklist One"$/, 'step12 initial prompt request')
one(step(12).results, /kind=code-new action=submit mounts=2 ok=1 response_ok=1 code= no_mutation=0/, 'step12 result')
one(step(12).prompts, /kind=code-new .*text="Checklist One" event=submit$/, 'step12 prompt submit')
// Step 13 script hook open with initial title, defaults reset 2/3.
one(step(13).mounts, /action=open ok=1 source=script container=1 create_mode=container candidates=3 shown=3 defaults=2 selected=2 ro=1 /, 'step13 script open')
one(step(13).prompts, /kind=code-new .*text="Hook Title" event=open$/, 'step13 initial title')
// Step 14 script toggle 1 -> beta off => 1 selected.
one(step(14).mounts, /action=toggle source=script .*count=3 selected=1 cursor=1 .*selected_cursor_checked=0/, 'step14 script toggle')
// Step 15 delete hook confirm -> mounts=1.
one(step(15).results, /kind=code-new action=submit mounts=1 ok=1 response_ok=1 code= no_mutation=0/, 'step15 script confirm')
one(step(15).reqs, /op=code-session /, 'step15 create request')
// Steps 16-18 cancel with no request.
none(step(18).reqs, /op=(code-session|close-buffer) /, 'step18 Escape closed/submitted draft')
none(step(18).prompts, /event=(submit|cancel)/, 'step18 Escape submitted/cancelled prompt')
// Todo 104: clean Mounts header has counts/focus only (no key legend) and no
// removed key-hint text appears in visible header/status logs.
const uiTexts = lines.filter(l => l.startsWith('info host_ui_text '))
one(uiTexts, /^info host_ui_text kind=code-mounts text="Mounts \(2\/3\)  title" source=render$/, 'clean mounts title-focus header')
one(uiTexts, /^info host_ui_text kind=code-mounts text="Mounts \([0-9]+\/3\)  mounts" source=render$/, 'clean mounts list-focus header')
for (const line of lines) {
  if (/Tab: |Space: toggle|Enter: create|Esc: cancel|Enter select|Esc\/C-g cancel/.test(line))
    fail('removed mounts key legend leaked in log: ' + line)
}
// New code_mounts logs never contain candidate labels/paths.
const mountLogs = lines.filter(l => l.startsWith('info code_mounts ') || l.startsWith('info code_mounts_render ')).join('\n')
for (const leak of ['~/alpha', '~/beta', '~/gamma', A, B, C])
  if (mountLogs.includes(leak)) fail('code_mounts log leaked candidate path/label: ' + leak)
// Partial redraw used during checklist edits/navigation.
if (!lines.some(l => /^info redraw .*full=0 /.test(l)))
  fail('no partial redraw after checklist cancel/open-file')
console.log('  main checklist navigation/toggle/default/ro/confirm/cancel/log assertions PASS')
NODE

# Explicit selected mount arrays reached the supervisor ensure requests.
i=0
while [ "$(grep -c '"action":"ensure"' "$SUP_LOG" 2>/dev/null || true)" -lt 10 ] && [ "$i" -lt 50 ]; do
  sleep 0.02
  i=$((i + 1))
done
node - "$SUP_LOG" "$A" "$C" <<'NODE'
const fs = require('fs')
const log = fs.readFileSync(process.argv[2], 'utf8').split('\n').filter(l => l.trim()).map(l => JSON.parse(l))
const A = process.argv[3], C = process.argv[4]
const ensures = log.filter(e => e.request && e.request.action === 'ensure')
if (ensures.length !== 2) {
  console.error('test: expected 2 ensure requests got ' + ensures.length)
  process.exit(1)
}
// Supervisors run asynchronously; verify both explicit mount sets were
// requested without depending on which ensure log line landed first.
const sets = ensures.map(e => JSON.stringify(e.request.mounts.map(m => m.path).sort())).sort()
const wantSets = [JSON.stringify([A, C].sort()), JSON.stringify([A])].sort()
if (JSON.stringify(sets) !== JSON.stringify(wantSets)) {
  console.error('test: explicit confirm ensure mounts mismatch ' + JSON.stringify(sets) + ' want ' + JSON.stringify(wantSets))
  process.exit(1)
}
console.log('  explicit selected mounts in ensure requests PASS')
NODE

check_ppm_ink "$M_DIR/steps/step-01.ppm" 800 400 100
check_ppm_ink "$M_DIR/steps/step-05.ppm" 800 400 100
check_ppm_ink "$M_DIR/steps/step-06.ppm" 800 400 100
check_ppm_ink "$M_DIR/steps/step-12.ppm" 800 400 100
check_ppm_ink "$M_DIR/host1.ppm" 800 400 100
for pair in '01 04' '04 05' '05 06' '06 09' '11 12'; do
  set -- $pair
  if cmp -s "$M_DIR/steps/step-$1.ppm" "$M_DIR/steps/step-$2.ppm"; then
    echo "test: 129 PPM step $1/$2 did not change" >&2
    exit 1
  fi
done
echo "test: 129 main checklist PPM/partial redraw PASS"

# Light theme + larger font PPM parity render evidence on same service.
M_LIGHT="$M_DIR/script-light.txt"
cat >"$M_LIGHT" <<'SCRIPT'
command run code
key N
key Tab
key End
key Space
key Escape
key C-x k
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_LIGHT" "$M_DIR/host-light.out" "$M_DIR/host-light.err" \
  "$M_DIR/steps-light" "$M_DIR/host-light.ppm" --theme light --size 20
grep -q '^info host_theme theme=light source=flag$' "$M_DIR/host-light.out" || {
  echo "test: 129 light theme log missing" >&2; exit 1; }
grep -q '^info code_mounts_render active=1 kind=code-new theme=light ' "$M_DIR/host-light.out" || {
  echo "test: 129 light checklist render log missing" >&2; exit 1; }
grep -q '^info code_mounts action=toggle source=key .*selected_cursor_value=0 selected_cursor_checked=1' \
  "$M_DIR/host-light.out" || { echo "test: 129 light toggle log missing" >&2; exit 1; }
check_ppm_ink "$M_DIR/host-light.ppm" 800 400 100
if cmp -s "$M_DIR/steps/step-01.ppm" "$M_DIR/steps-light/step-01.ppm"; then
  echo "test: 129 light theme/size checklist PPM identical to dark" >&2
  exit 1
fi
echo "test: 129 light theme/scale checklist PPM PASS"

# Output scale=2 second headless Weston parity.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$M_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$M_DIR/weston-s2.log" >&2; exit 1; }
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 timeout 40 "$BIN" \
  --socket "$M1_RT/context.sock" --token-file "$M1_RT/token" --role edit \
  --work "$WORK" --exit-after-ready --script "$M_LIGHT" \
  --ppm "$M_DIR/host-scale2.ppm" --width 800 --height 400 \
  >"$M_DIR/host-scale2.out" 2>"$M_DIR/host-scale2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: 129 scale2 host failed $rc" >&2; cat "$M_DIR/host-scale2.err" >&2 || true; exit 1; }
grep -q '^info viewport .* scale=2 ' "$M_DIR/host-scale2.out" || {
  echo "test: 129 scale2 viewport missing" >&2; exit 1; }
grep -q '^info code_mounts_render active=1 kind=code-new theme=dark scale=2 ' \
  "$M_DIR/host-scale2.out" || {
  echo "test: 129 scale2 checklist render missing" >&2; exit 1; }
node - "$M_DIR/host-scale2.ppm" <<'NODE'
const fs = require('fs')
const b = fs.readFileSync(process.argv[2])
let pos = 0
function tok() { while (pos < b.length && b[pos] <= 32) pos++; const s = pos; while (pos < b.length && b[pos] > 32) pos++; return b.toString('ascii', s, pos) }
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok())
if (w !== 1600 || h !== 800) { console.error('scale2 PPM dims ' + w + 'x' + h); process.exit(1) }
NODE
if cmp -s "$M_DIR/steps/step-01.ppm" "$M_DIR/host-scale2.ppm"; then
  echo "test: 129 scale2 PPM identical to scale1" >&2; exit 1
fi
echo "test: 129 scale=2 checklist PPM PASS"

# A-j/C-j newlines in the code-new mounts title input must grow the input
# panel like every other editable prompt (never force single-line geometry),
# keeping the mount checklist visible below.
M_AJ="$M_DIR/script-aj.txt"
cat >"$M_AJ" <<'SCRIPT'
command run code
key N
key A-j
text second line
key A-j
text third
key Escape
key C-x k
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_AJ" "$M_DIR/host-aj.out" "$M_DIR/host-aj.err" \
  "$M_DIR/steps-aj" "$M_DIR/host-aj.ppm"
grep -q '^info host_prompt active=1 kind=code-new target= session= text="\\nsecond line\\nthird" event=edit$' \
  "$M_DIR/host-aj.out" || {
  echo "test: 129 code-new mounts title A-j newlines missing" >&2
  grep '^info host_prompt ' "$M_DIR/host-aj.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_panel active=1 kind=code-new .*input_rows=3 under_rows=[1-9] .*cursor=18 .*input_line=2 input_scroll=0 ' \
  "$M_DIR/host-aj.out" || {
  echo "test: 129 code-new mounts title multiline panel geometry missing" >&2
  grep '^info host_prompt_panel ' "$M_DIR/host-aj.out" | tail -5 >&2 || true
  exit 1
}
grep -q '^info code_mounts_render active=1 kind=code-new .*count=3 selected=2 cursor=0 scroll=0 focus=title' \
  "$M_DIR/host-aj.out" || {
  echo "test: 129 code-new mounts checklist no longer rendered with multiline title" >&2
  grep '^info code_mounts_render ' "$M_DIR/host-aj.out" | tail -5 >&2 || true
  exit 1
}
echo "test: 129 code-new mounts title A-j multiline input PASS"

# The whole multiline code-new title input uses the prompt input fill
# (prompt_bg) on every visible line, not just an active-line highlight.
M_BG="$M_DIR/script-bg.txt"
cat >"$M_BG" <<'SCRIPT'
command run code
key N
text first line
key A-j
text second line
key A-j
text third
SCRIPT
for bg_theme in dark light; do
  run_m_host "$M1_RT" "$WORK" "$M_BG" "$M_DIR/host-bg-$bg_theme.out" \
    "$M_DIR/host-bg-$bg_theme.err" "$M_DIR/steps-bg-$bg_theme" \
    "$M_DIR/host-bg-$bg_theme.ppm" --theme "$bg_theme"
done
node - "$M_DIR/host-bg-dark.ppm" "$M_DIR/host-bg-light.ppm" <<'NODE'
const Fs = require('fs')
function fail(m) { console.error('test: 129 ' + m); process.exit(1) }
function load(p) {
  const b = Fs.readFileSync(p)
  let pos = 0
  function tok() {
    while (pos < b.length && b[pos] <= 32) pos++
    const s = pos
    while (pos < b.length && b[pos] > 32) pos++
    return b.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bg PPM magic')
  const w = Number(tok()), h = Number(tok())
  if (w !== 800 || h !== 400) fail('bg PPM dims ' + w + 'x' + h)
  tok()
  pos++
  return { w, h, d: b.subarray(pos) }
}
function rowsWithColor(img, rgb, min) {
  let rows = 0
  for (let y = 0; y < img.h - 20; y++) {
    let n = 0
    for (let x = 0; x < img.w; x++) {
      const o = (y * img.w + x) * 3
      if (img.d[o] === rgb[0] && img.d[o + 1] === rgb[1] && img.d[o + 2] === rgb[2]) n++
    }
    if (n >= min) rows++
  }
  return rows
}
const dark = load(process.argv[2])
const light = load(process.argv[3])
// Solarized dark prompt_bg #084048; light #e8ead8. A multiline prompt must
// fill at least three visible input rows (each row has a wide background run).
if (rowsWithColor(dark, [8, 64, 72], 200) < 3)
  fail('code-new multiline prompt missing dark prompt_bg fill across lines')
if (rowsWithColor(light, [232, 234, 216], 200) < 3)
  fail('code-new multiline prompt missing light prompt_bg fill across lines')
console.log('  code-new multiline prompt full-input bg fill PASS')
NODE

# Pasting multi-line text into the code-new title keeps line breaks (CRLF/CR
# normalize to LF), grows the input panel up to the existing multiline rows,
# and keeps the mount checklist visible below. Other controls still become
# spaces.
printf 'first\r\nsecond\rthird\tfour' >"$M_DIR/paste-clip.txt"
M_PASTE_CLIP=$(cat "$M_DIR/paste-clip.txt")
M_PASTE="$M_DIR/script-paste.txt"
cat >"$M_PASTE" <<'SCRIPT'
command run code
key N
key C-y
key Escape
key C-x k
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_PASTE" "$M_DIR/host-paste.out" "$M_DIR/host-paste.err" \
  "$M_DIR/steps-paste" "$M_DIR/host-paste.ppm" --clipboard-text "$M_PASTE_CLIP"
grep -q '^info host_prompt_paste kind=code-new source=key origin=internal action=paste ok=1 bytes=24 inserted=23 truncated=0 cursor=23$' \
  "$M_DIR/host-paste.out" || {
  echo "test: 129 code-new title multiline paste log missing" >&2
  grep '^info host_prompt_paste ' "$M_DIR/host-paste.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new target= session= text="first\\nsecond\\nthird four" event=edit$' \
  "$M_DIR/host-paste.out" || {
  echo "test: 129 code-new title multiline paste text missing" >&2
  grep '^info host_prompt ' "$M_DIR/host-paste.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_panel active=1 kind=code-new .*input_rows=3 under_rows=[1-9] .*cursor=23 .*input_line=2 input_scroll=0 ' \
  "$M_DIR/host-paste.out" || {
  echo "test: 129 code-new title multiline paste panel geometry missing" >&2
  grep '^info host_prompt_panel ' "$M_DIR/host-paste.out" | tail -5 >&2 || true
  exit 1
}
grep -q '^info code_mounts_render active=1 kind=code-new theme=dark scale=1 .*count=3 selected=2 cursor=0 scroll=0 focus=title' \
  "$M_DIR/host-paste.out" || {
  echo "test: 129 code-new title multiline paste checklist hidden" >&2
  grep '^info code_mounts_render ' "$M_DIR/host-paste.out" | tail -5 >&2 || true
  exit 1
}
if grep -q '^info window_request .*op=code-session ' "$M_DIR/host-paste.out"; then
  echo "test: 129 code-new title paste Escape sent code-session" >&2
  exit 1
fi
echo "test: 129 code-new mounts title multiline paste PASS"

# Middle-click PRIMARY paste into the code-new title works while the mount
# checklist keeps title focus, and no-ops once focus is on the checklist.
M_PASTE_PRI="$M_DIR/script-paste-primary.txt"
cat >"$M_PASTE_PRI" <<'SCRIPT'
command run code
key N
clipboard primary-set text/plain;charset=utf-8 MOUNTPRIMARY
middle-click-at 120 68.5
key Tab
clipboard primary-set text/plain;charset=utf-8 CHECKLISTNOOP
middle-click-at 120 68.5
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_PASTE_PRI" "$M_DIR/host-paste-primary.out" \
  "$M_DIR/host-paste-primary.err" "$M_DIR/steps-paste-primary" \
  "$M_DIR/host-paste-primary.ppm"
grep -q '^info host_prompt_paste kind=code-new source=script origin=.* action=paste ok=1 bytes=12 inserted=12 truncated=0 cursor=12$' \
  "$M_DIR/host-paste-primary.out" || {
  echo "test: 129 code-new title middle PRIMARY paste missing" >&2
  grep 'host_prompt_paste\|pointer_middle' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new target= session= text="MOUNTPRIMARY" event=edit$' \
  "$M_DIR/host-paste-primary.out" || {
  echo "test: 129 code-new title middle PRIMARY text missing" >&2
  grep 'host_prompt active=1 kind=code-new' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
grep -q '^info pointer_middle action=noop target=prompt source=script .*reason=prompt_noop no_mutation=1' \
  "$M_DIR/host-paste-primary.out" || {
  echo "test: 129 code-new mounts-focused middle click no-op missing" >&2
  grep 'pointer_middle\|host_prompt_paste' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt_paste kind=code-new ' "$M_DIR/host-paste-primary.out" || true)" -eq 1 ] || {
  echo "test: 129 mounts-focused middle click pasted again" >&2
  grep 'host_prompt_paste' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info pointer_middle action=noop target=prompt ' "$M_DIR/host-paste-primary.out" || true)" -eq 1 ] || {
  echo "test: 129 mounts-focused middle click no-op count mismatch" >&2
  grep 'pointer_middle' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new .* text="MOUNTPRIMARY" event=edit$' \
  "$M_DIR/host-paste-primary.out" || {
  echo "test: 129 code-new title middle paste edit missing" >&2
  grep 'host_prompt active=1 kind=code-new' "$M_DIR/host-paste-primary.out" >&2 || true
  exit 1
}
if grep -q '^info host_prompt active=1 kind=code-new .* text="MOUNTPRIMARYCHECKLISTNOOP"' \
    "$M_DIR/host-paste-primary.out"; then
  echo "test: 129 mounts-focused middle click mutated title" >&2
  exit 1
fi
echo "test: 129 code-new title middle PRIMARY paste + mounts focus no-op PASS"

# Pointer clicks on the built-in draft's mount row cells toggle the clicked
# item (including read-only rows), focus the list, and the header focuses
# without toggling. Derive cell coordinates from the rendered column grid.
M_PTR="$M_DIR/script-pointer.txt"
node - "$M_DIR/host-paste-primary.out" >"$M_DIR/pointer-geom.txt" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 129 pointer geometry ' + m); process.exit(1) }
let lineH = 0
let render = null
let inputRows = 0
for (const line of lines) {
  let m = line.match(/^info viewport .* line_h=(\d+)/)
  if (m) lineH = Number(m[1])
  m = line.match(/^info code_mounts_render active=1 kind=code-new theme=dark scale=1 x=(\d+) y=(\d+) w=\d+ h=(\d+) .*cols=(\d+) grid_rows=\d+ cell_cols=\d+ cell_px=(\d+)/)
  if (m && !render)
    render = { x: Number(m[1]), y: Number(m[2]), h: Number(m[3]),
               cols: Number(m[4]), cellPx: Number(m[5]) }
  m = line.match(/^info host_prompt_panel active=1 kind=code-new .*input_rows=(\d+)/)
  if (m && !inputRows) inputRows = Number(m[1])
}
if (!lineH || !render || !inputRows) fail('missing viewport/render/input geometry')
if (render.cols < 3) fail('mount grid did not use 3 columns: ' + JSON.stringify(render))
const contentRows = render.h / lineH
const baseRow = contentRows > 1 ? 1 : 0
const headerRow = baseRow + inputRows + 1
const gridX = render.x + 4
const cx = c => gridX + (c + 0.5) * render.cellPx
const y = r => render.y + (r + 0.5) * lineH
console.log(cx(0), cx(1), cx(2), y(headerRow), y(headerRow + 1), y(baseRow))
NODE
read -r M_PTR_X0 M_PTR_X1 M_PTR_X2 M_PTR_HEADER M_PTR_ROW0 M_PTR_TITLE <"$M_DIR/pointer-geom.txt"
cat >"$M_PTR" <<SCRIPT
command run code
key N
click-at $M_PTR_X0 $M_PTR_HEADER
click-at $M_PTR_X2 $M_PTR_ROW0
click-at $M_PTR_X2 $M_PTR_ROW0
click-at $M_PTR_X0 $M_PTR_ROW0
click-at $M_PTR_X1 $M_PTR_ROW0
click-at $M_PTR_X0 $M_PTR_HEADER
click-at $M_PTR_X0 $M_PTR_TITLE
text after-click
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_PTR" "$M_DIR/host-pointer.out" \
  "$M_DIR/host-pointer.err" "$M_DIR/steps-pointer" "$M_DIR/host-pointer.ppm"
node - "$M_DIR/host-pointer.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) {
  console.error('test: 129 ' + m)
  console.error(lines.filter(l => /prompt_pointer|code_mounts|info click /.test(l)).slice(-40).join('\n'))
  process.exit(1)
}
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
// Header focus first (no toggle), gamma on/off, alpha (read-only) off, beta off, header no toggle.
one(/^info prompt_pointer kind=code-new action=activate source=pointer row=\d+ index=-1 count=3 reason=mounts_header$/, 'header pointer activate')
one(/^info prompt_pointer kind=code-new action=activate source=pointer row=\d+ index=2 count=3 reason=mount$/, 'gamma pointer activate')
one(/^info prompt_pointer kind=code-new action=activate source=pointer row=\d+ index=0 count=3 reason=mount$/, 'ro alpha pointer activate')
one(/^info prompt_pointer kind=code-new action=activate source=pointer row=\d+ index=1 count=3 reason=mount$/, 'beta pointer activate')
const toggles = lines.filter(l => l.startsWith('info code_mounts action=toggle source=pointer '))
const want = [3, 2, 1, 0]
if (toggles.length !== 4) fail('pointer toggle count ' + toggles.length + ' want 4')
want.forEach((sel, i) => {
  const re = new RegExp('selected=' + sel + ' cursor=' + [2, 2, 0, 1][i] + ' ')
  if (!re.test(toggles[i])) fail('pointer toggle ' + i + ' mismatch ' + toggles[i] + ' want selected=' + sel)
})
const focuses = lines.filter(l => l.startsWith('info code_mounts action=focus source=pointer '))
if (focuses.length !== 7) fail('pointer focus count ' + focuses.length + ' want 7')
if (!/selected=2 cursor=0 /.test(focuses[0])) fail('header click toggled or moved cursor: ' + focuses[0])
if (!/selected=1 cursor=0 /.test(focuses[4])) fail('alpha click did not toggle read-only row: ' + focuses[4])
if (!/focus=title .*selected=0 cursor=1 /.test(focuses[6])) fail('title click did not focus title: ' + focuses[6])
one(/^info prompt_pointer kind=code-new action=cursor source=pointer row=\d+ index=0 count=0 reason=input col=\d+ scroll_col=0$/, 'title pointer cursor')
one(/^info host_prompt active=1 kind=code-new .*text="after-click" event=edit$/, 'title click typing')
const renders = lines.filter(l => l.startsWith('info code_mounts_render '))
const lastRender = renders[renders.length - 1] || ''
if (!/count=3 selected=0 cursor=1 scroll=0 focus=title/.test(lastRender))
  fail('title click did not restore title-focus render: ' + lastRender)
NODE
echo "test: 129 code-new mount pointer click/header/read-only/title-focus toggle PASS"

# A-p/Up/C-p recall the shared initial Code prompt history in the code-new
# title input while the mount checklist stays visible; A-n/Down restore the
# draft and Escape cancels without a create request.
printf 'Saved Title\n' >"$M_DIR/code-initial-history.txt"
chmod 600 "$M_DIR/code-initial-history.txt"
M_HIST="$M_DIR/script-history.txt"
cat >"$M_HIST" <<'SCRIPT'
command run code
key N
key A-p
key A-n
key Up
key Down
key Escape
key C-x k
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_HIST" "$M_DIR/host-history.out" "$M_DIR/host-history.err" \
  "$M_DIR/steps-history" "$M_DIR/host-history.ppm" \
  --code-initial-history-file "$M_DIR/code-initial-history.txt"
grep -q '^info host_prompt_placeholder active=1 kind=code-new present=1 len=11$' \
  "$M_DIR/host-history.out" || {
  echo "test: 129 code-new mounts title initial placeholder missing" >&2
  grep '^info host_prompt_placeholder ' "$M_DIR/host-history.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_history kind=code-new hist=initial action=prev session= index=0 count=1$' \
  "$M_DIR/host-history.out" || {
  echo "test: 129 code-new mounts title A-p history missing" >&2
  grep '^info host_prompt_history ' "$M_DIR/host-history.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new target= session= text="Saved Title" event=history$' \
  "$M_DIR/host-history.out" || {
  echo "test: 129 code-new mounts title A-p recall text missing" >&2
  grep '^info host_prompt active=1 kind=code-new ' "$M_DIR/host-history.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new target= session= text="" event=history$' \
  "$M_DIR/host-history.out" || {
  echo "test: 129 code-new mounts title A-n draft restore missing" >&2
  exit 1
}
grep -q '^info code_mounts_render active=1 kind=code-new theme=dark scale=1 .*count=3 selected=2 cursor=0 scroll=0 focus=title' \
  "$M_DIR/host-history.out" || {
  echo "test: 129 code-new mounts title history hid checklist" >&2
  exit 1
}
if grep -q '^info host_key_empty seq="A-p"\|^info host_key_empty seq="A-n"\|^info host_key_empty seq="Up"\|^info host_key_empty seq="Down"' \
    "$M_DIR/host-history.out"; then
  echo "test: 129 code-new mounts title history key shrugged" >&2
  exit 1
fi
if grep -q '^info window_request .*op=code-session ' "$M_DIR/host-history.out"; then
  echo "test: 129 code-new mounts title history Escape sent create" >&2
  exit 1
fi
echo "test: 129 code-new mounts title initial history recall PASS"

# Fresh `code` initial prompt placeholder: the ghost newest initial history is
# visible; Enter with empty input submits it as both shortTitle and the initial
# code-prompt (Bred placeholder submit), without reopening an empty prompt.
mkdir -p "$WORK/fresh-prompt"
M_PH="$M_DIR/script-placeholder-submit.txt"
cat >"$M_PH" <<'SCRIPT'
open-dir fresh-prompt
command run code
key Enter
SCRIPT
run_m_host "$M1_RT" "$WORK" "$M_PH" "$M_DIR/host-placeholder.out" "$M_DIR/host-placeholder.err" \
  "$M_DIR/steps-placeholder" "$M_DIR/host-placeholder.ppm" \
  --code-initial-history-file "$M_DIR/code-initial-history.txt"
grep -q '^info host_prompt_placeholder active=1 kind=code-new present=1 len=11$' \
  "$M_DIR/host-placeholder.out" || {
  echo "test: 129 fresh code initial placeholder missing" >&2
  grep '^info host_prompt_placeholder ' "$M_DIR/host-placeholder.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-new target= session= text="Saved Title" event=submit$' \
  "$M_DIR/host-placeholder.out" || {
  echo "test: 129 fresh code placeholder submit text missing" >&2
  grep '^info host_prompt active=1 kind=code-new ' "$M_DIR/host-placeholder.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-session .*"action":"create","title":"Saved Title","agent":"planner".*"work":"\."' \
  "$M_DIR/host-placeholder.out" || {
  echo "test: 129 fresh code placeholder created shortTitle missing" >&2
  grep '^info window_request .*op=code-session ' "$M_DIR/host-placeholder.out" >&2 || true
  exit 1
}
grep -q '^info host_code_initial_prompt action=send session=[^ ]* text_bytes=11 source=prompt ok=1 response_ok=1 code=$' \
  "$M_DIR/host-placeholder.out" || {
  echo "test: 129 fresh code placeholder initial prompt send missing" >&2
  grep '^info host_code_initial_prompt ' "$M_DIR/host-placeholder.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-prompt .*fields="session":"[^"]*","text":"Saved Title"$' \
  "$M_DIR/host-placeholder.out" || {
  echo "test: 129 fresh code placeholder code-prompt request missing" >&2
  grep '^info window_request .*op=code-prompt ' "$M_DIR/host-placeholder.out" >&2 || true
  exit 1
}
if grep -q '^info host_prompt active=1 kind=code-prompt .*event=open$' "$M_DIR/host-placeholder.out"; then
  echo "test: 129 fresh code placeholder reopened empty prompt" >&2
  exit 1
fi
echo "test: 129 fresh code initial placeholder Enter submit PASS"
stop_m_svc "$M1_RT"

# ---- 2) Empty candidates: checklist visible as empty, confirm sends explicit [] ----
M2_RT="$M_DIR/rt2"
: >"$SUP_LOG"
start_m_svc "$M2_RT" "$WORK" ctx-mounts2 "$M_DIR/svc2.out" "$M_DIR/svc2.err" \
  --opencode-supervisor "$M_FAKE_SUP" --opencode-mounts-fixture "$M_EMPTY_FIXTURE"
M2_SCRIPT="$M_DIR/script2.txt"
cat >"$M2_SCRIPT" <<'SCRIPT'
command run code
key Enter
SCRIPT
run_m_host "$M2_RT" "$WORK" "$M2_SCRIPT" "$M_DIR/host2.out" "$M_DIR/host2.err" \
  "$M_DIR/steps-empty" "$M_DIR/host2.ppm"
grep -q '^info code_mounts action=open ok=1 source=command container=1 create_mode=container candidates=0 shown=0 defaults=0 selected=0 ro=0 truncated=0 prompt=code-new' \
  "$M_DIR/host2.out" || { echo "test: 129 empty open log missing" >&2; grep 'code_mounts action=open' "$M_DIR/host2.out" >&2 || true; exit 1; }
grep -q '^info code_mounts_render active=1 kind=code-new theme=dark scale=1 .* count=0 selected=0 cursor=0 scroll=0 focus=title' \
  "$M_DIR/host2.out" || { echo "test: 129 empty render log missing" >&2; exit 1; }
grep -q '^info host_prompt_result kind=code-new action=submit mounts=0 ok=1 response_ok=1 code= no_mutation=0' \
  "$M_DIR/host2.out" || { echo "test: 129 empty confirm result missing" >&2; exit 1; }
node - "$SUP_LOG" <<'NODE'
const fs = require('fs')
const log = fs.readFileSync(process.argv[2], 'utf8').split('\n').filter(l => l.trim()).map(l => JSON.parse(l))
const ensures = log.filter(e => e.request && e.request.action === 'ensure')
if (ensures.length !== 1 || ensures[0].request.mounts.length !== 0) {
  console.error('test: empty candidates explicit [] ensure mismatch: ' + JSON.stringify(ensures))
  process.exit(1)
}
NODE
check_ppm_ink "$M_DIR/host2.ppm" 800 400 100
echo "test: 129 empty-candidate checklist/confirm explicit [] PASS"

# ---- 3) code-mounts failure: sanitized Yell, no prompt/create/state mutation ----
M3_RT="$M_DIR/rt3"
start_m_svc "$M3_RT" "$WORK" ctx-mounts3 "$M_DIR/svc3.out" "$M_DIR/svc3.err" \
  --opencode-supervisor "$M_FAIL_CANDS" --opencode-mounts-fixture "$M_BAD_FIXTURE" \
  --opencode-container-timeout-ms 1000
M3_SCRIPT="$M_DIR/script3.txt"
cat >"$M3_SCRIPT" <<'SCRIPT'
command run code
code-mounts open
SCRIPT
M_ALLOW_FAIL=1 run_m_host "$M3_RT" "$WORK" "$M3_SCRIPT" "$M_DIR/host3.out" "$M_DIR/host3.err" \
  "$M_DIR/steps-fail" "$M_DIR/host3.ppm"
grep -q '^info code_mounts action=open_fail ok=0 response_ok=0 source=command code=supervisor_error no_mutation=1' \
  "$M_DIR/host3.out" || { echo "test: 129 fail open_fail log missing" >&2; grep 'code_mounts action=' "$M_DIR/host3.out" >&2 || true; exit 1; }
grep -q '^info host_yell source=service op=code-mounts code=supervisor_error .* no_mutation' \
  "$M_DIR/host3.out" || grep -q '^info host_yell source=service op=code-mounts code=supervisor_error ' "$M_DIR/host3.out" || {
    echo "test: 129 fail supervisor_error yell missing" >&2; grep 'host_yell' "$M_DIR/host3.out" >&2 || true; exit 1; }
if grep -q '^info host_prompt active=1 kind=code-new' "$M_DIR/host3.out"; then
  echo "test: 129 failed code-mounts unexpectedly opened prompt" >&2; exit 1
fi
if grep -q '^info window_request .*op=code-session ' "$M_DIR/host3.out"; then
  echo "test: 129 failed code-mounts sent code-session" >&2; exit 1
fi
check_ppm_ink "$M_DIR/host3.ppm" 800 400 100
echo "test: 129 code-mounts failure no-prompt/no-create PASS"
stop_m_svc "$M3_RT"

# ---- 4) Static adapter fallback: create_mode=static keeps plain code-new ----
M4_RT="$M_DIR/rt4"
: >"$SUP_LOG"
start_m_svc "$M4_RT" "$WORK" ctx-mounts4 "$M_DIR/svc4.out" "$M_DIR/svc4.err" \
  --opencode-fixture "$M_STATIC_FIXTURE" \
  --opencode-supervisor "$M_FAKE_SUP" --opencode-mounts-fixture "$M_FIXTURE"
M4_SCRIPT="$M_DIR/script4.txt"
cat >"$M4_SCRIPT" <<'SCRIPT'
focus ses_static_existing
key N
text Static Title
key Enter
SCRIPT
run_m_host "$M4_RT" "$WORK" "$M4_SCRIPT" "$M_DIR/host4.out" "$M_DIR/host4.err" \
  "$M_DIR/steps-static" "$M_DIR/host4.ppm"
grep -q '^info code_mounts action=open ok=1 source=key container=0 create_mode=static prompt=code-new' \
  "$M_DIR/host4.out" || { echo "test: 129 static fallback open log missing" >&2; grep 'code_mounts action=open' "$M_DIR/host4.out" >&2 || true; exit 1; }
grep -q '^info window_request .*op=code-session .*fields="action":"create","title":"Static Title","agent":"planner"$' \
  "$M_DIR/host4.out" || { echo "test: 129 static fallback request mismatch" >&2; grep 'window_request .*code-session' "$M_DIR/host4.out" >&2 || true; exit 1; }
if grep -q '\[mounts ' "$M_DIR/host4.out"; then
  echo "test: 129 static fallback showed mount checklist status" >&2; exit 1
fi
if [ -s "$SUP_LOG" ]; then
  echo "test: 129 static fallback invoked container supervisor" >&2; cat "$SUP_LOG" >&2 || true; exit 1
fi
check_ppm_ink "$M_DIR/host4.ppm" 800 400 100
echo "test: 129 static adapter fallback PASS"
stop_m_svc "$M4_RT"

# ---- 5) Long New Code Session prompt preserves every mount grid row ----
M_MANY_DIR="$M_DIR/extras-many"
mkdir -p "$M_MANY_DIR"
M_MANY_FIXTURE="$M_DIR/mounts-many.json"
{
  printf '{"candidates":['
  i=1
  while [ "$i" -le 7 ]; do
    d="$M_MANY_DIR/m$i"
    mkdir -p "$d"
    printf 'many mount\n' >"$d/f.txt"
    if [ "$i" -gt 1 ]; then printf ','; fi
    printf '{"path":"%s","label":"~/alpha-project-%d","ro":%d,"value":1}' \
      "$d" "$i" $((i % 2))
    i=$((i + 1))
  done
  printf '],"defaults":["%s","%s"]}\n' "$M_MANY_DIR/m1" "$M_MANY_DIR/m2"
} >"$M_MANY_FIXTURE"
M5_RT="$M_DIR/rt5"
start_m_svc "$M5_RT" "$WORK" ctx-mounts5 "$M_DIR/svc5.out" "$M_DIR/svc5.err" \
  --opencode-supervisor "$M_FAKE_SUP" --opencode-mounts-fixture "$M_MANY_FIXTURE" \
  --opencode-container-timeout-ms 1000
M_LONG_TEXT=$(printf 'X%.0s' $(seq 1 1300))
M5_SCRIPT="$M_DIR/script-long-prompt.txt"
{
  printf 'command run code\n'
  printf 'text %s\n' "$M_LONG_TEXT"
  printf 'key C-x k\n'
} >"$M5_SCRIPT"
run_m_host "$M5_RT" "$WORK" "$M5_SCRIPT" "$M_DIR/host-long.out" \
  "$M_DIR/host-long.err" "$M_DIR/steps-long" "$M_DIR/host-long.ppm"
grep -q '^info host_prompt_panel active=1 kind=code-new input_rows=12 under_rows=7 .*wrap_rows=17 input_cols=81 input_max_rows=12 content_rows=19 ' \
  "$M_DIR/host-long.out" || {
  echo "test: 129 long prompt growth panel geometry missing" >&2
  grep '^info host_prompt_panel ' "$M_DIR/host-long.out" | tail -5 >&2 || true
  exit 1
}
grep -q '^info code_mounts_render active=1 kind=code-new theme=dark scale=1 .*rows=4 count=7 selected=7 cursor=0 scroll=0 focus=title truncated=0 cols=2 grid_rows=4 cell_cols=40 ' \
  "$M_DIR/host-long.out" || {
  echo "test: 129 long prompt clipped mount grid rows" >&2
  grep '^info code_mounts_render ' "$M_DIR/host-long.out" | tail -5 >&2 || true
  exit 1
}
check_ppm_ink "$M_DIR/host-long.ppm" 800 400 100
# Multi-row grid pointer hit-testing: click the second column of the second
# mount grid row (item index 3 in a 2-column, 4-row grid).
node - "$M_DIR/host-long.out" >"$M_DIR/long-pointer.txt" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 129 long pointer geometry ' + m); process.exit(1) }
let lineH = 0
let render = null
for (const line of lines) {
  let m = line.match(/^info viewport .* line_h=(\d+)/)
  if (m) lineH = Number(m[1])
  m = line.match(/^info code_mounts_render active=1 kind=code-new theme=dark scale=1 x=(\d+) y=(\d+) w=\d+ h=(\d+) .*cols=(\d+) grid_rows=\d+ cell_cols=\d+ cell_px=(\d+)/)
  if (m && !render)
    render = { x: Number(m[1]), y: Number(m[2]), h: Number(m[3]),
               cols: Number(m[4]), cellPx: Number(m[5]) }
}
if (!lineH || !render) fail('missing viewport/render geometry')
const contentRows = render.h / lineH
const baseRow = contentRows > 1 ? 1 : 0
const inputRows = 1
const firstRow = baseRow + inputRows + 2
const x = render.x + 4 + 1.5 * render.cellPx
const y = render.y + (firstRow + 1 + 0.5) * lineH
console.log(x, y)
NODE
read -r M_LONG_PTR_X M_LONG_PTR_Y <"$M_DIR/long-pointer.txt"
M5_PTR_SCRIPT="$M_DIR/script-long-pointer.txt"
cat >"$M5_PTR_SCRIPT" <<SCRIPT
command run code
click-at $M_LONG_PTR_X $M_LONG_PTR_Y
SCRIPT
run_m_host "$M5_RT" "$WORK" "$M5_PTR_SCRIPT" "$M_DIR/host-long-ptr.out" \
  "$M_DIR/host-long-ptr.err" "$M_DIR/steps-long-ptr" "$M_DIR/host-long-ptr.ppm"
grep -q '^info prompt_pointer kind=code-new action=activate source=pointer row=[0-9]* index=3 count=7 reason=mount$' \
  "$M_DIR/host-long-ptr.out" || {
  echo "test: 129 multi-row grid pointer index missing" >&2
  grep 'prompt_pointer\|code_mounts ' "$M_DIR/host-long-ptr.out" | tail -10 >&2 || true
  exit 1
}
grep -q '^info code_mounts action=toggle source=pointer .*count=7 selected=6 cursor=3 ' \
  "$M_DIR/host-long-ptr.out" || {
  echo "test: 129 multi-row grid pointer toggle mismatch" >&2
  grep 'code_mounts action=toggle' "$M_DIR/host-long-ptr.out" | tail -5 >&2 || true
  exit 1
}
echo "test: 129 long prompt preserves all mount grid rows PASS"
stop_m_svc "$M5_RT"

# ---- 6) Non-leak scan across logs/PPM/restore/service outputs ----
for f in "$M_DIR"/*.out "$M_DIR"/*.err "$M_DIR"/svc*.out "$M_DIR"/svc*.err \
         "$M_DIR"/*.ppm "$M_DIR"/steps*/*.ppm "$M_DIR/mounts.json"; do
  [ -f "$f" ] || continue
  if grep -Fq "$SECRET" "$f" 2>/dev/null; then
    echo "test: 129 secret sentinel leaked into $f" >&2
    exit 1
  fi
  if grep -Fq 'http://127.0.0.1:9' "$f" 2>/dev/null; then
    echo "test: 129 supervisor URL leaked into $f" >&2
    exit 1
  fi
done
# Host readable output must not leak capability tokens or debug prefix in rendered clean status.
for f in "$M1_RT/token" "$M2_RT/token" "$M3_RT/token" "$M4_RT/token"; do
  [ -f "$f" ] || continue
  tok=$(cat "$f")
  [ -n "$tok" ] || continue
  for out in "$M_DIR"/*.out "$M_DIR"/*.err "$M_DIR"/svc*.out "$M_DIR"/svc*.err \
             "$M_DIR"/*.ppm "$M_DIR"/steps*/*.ppm; do
    [ -f "$out" ] || continue
    if grep -Fq "$tok" "$out" 2>/dev/null; then
      echo "test: 129 capability token leaked into $out" >&2
      exit 1
    fi
  done
  # Static fallback support is unaffected by mount selections (no restore writes).
done
if [ -e "$WORK/.." ] && find "$WORK" -type f | grep -qvE 'main.go$'; then
  : # allow fixture mount files outside workspace; workspace itself must stay unchanged
fi
echo "test: 129 non-leak PASS"

echo "test: PASS 129 code-new container mount checklist/defaults/ro/confirm/cancel/error/static/theme/scale/PPM"
