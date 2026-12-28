#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Built-in top attribution overlay host UI (todo 062): additive trich columns
# (profile/context/kind/ref), attribution summary header, filtering/sorting by
# attribution fields, windowed processes-update redraws on metadata changes,
# and preservation of the 058 host-window-only role/redaction boundary.
TA_DIR="$TMP/top-attribution"
TA_RUNTIME="$TA_DIR/runtime"
TA_WORK="$TA_DIR/work"
TA_SOCK="$TA_RUNTIME/context.sock"
TA_TOKEN="$TA_RUNTIME/token"
TA_HOSTTOKEN="$TA_RUNTIME/host-token"
TA_STEPS="$TA_DIR/steps"
TA_PROC="$TA_DIR/procroot"
TA_ATTR="$TA_DIR/attrib"
TA_PROFILE="$TA_DIR/profile.json"
mkdir -p "$TA_RUNTIME" "$TA_WORK" "$TA_STEPS"
chmod 700 "$TA_RUNTIME"
cp -R "$ROOT/logic-go/fixtures/procfs/attribution" "$TA_PROC"
cp -R "$ROOT/logic-go/fixtures/attribution" "$TA_ATTR"
find "$TA_ATTR" -type d -exec chmod 700 {} +
find "$TA_ATTR" -type f -exec chmod 600 {} +
chmod 700 "$TA_ATTR"
cat >"$TA_PROFILE" <<'EOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF

"$GO_WRAPPER" --service socket --runtime-dir "$TA_RUNTIME" \
  --work "$TA_WORK" --context-id ctx-host-top-attrib --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$TA_PROC" --attrib-root "$TA_ATTR" \
  --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TA_DIR/svc.out" 2>"$TA_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TA_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top attribution service exited early" >&2
    cat "$TA_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TA_SOCK" ] || {
  echo "test: top attribution context socket missing" >&2
  cat "$TA_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TA_HOSTTOKEN" ] || {
  echo "test: top attribution host-token missing" >&2
  cat "$TA_DIR/svc.err" >&2 || true
  exit 1
}
TA_TOKEN_VALUE=$(cat "$TA_TOKEN")
TA_HOSTTOKEN_VALUE=$(cat "$TA_HOSTTOKEN")

run_ta_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TA_SOCK" --token-file "$TA_TOKEN" \
    --host-token-file "$TA_HOSTTOKEN" --role edit --work "$TA_WORK" \
    --profile-config "$TA_PROFILE" --exit-after-ready --windowed-view \
    --width 900 --height 420 --script "$script" \
    --ppm-step-dir "$TA_STEPS/$name" --ppm "$TA_DIR/$name.ppm" \
    >"$TA_DIR/$name.out" 2>"$TA_DIR/$name.err" "$@"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top attribution host $name exited $rc" >&2
    cat "$TA_DIR/$name.out" "$TA_DIR/$name.err" >&2 || true
    tail -30 "$TA_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TA_DIR/$name.err" || {
    echo "test: top attribution host $name missing ready stage" >&2
    cat "$TA_DIR/$name.err" >&2 || true
    exit 1
  }
}

cat >"$TA_DIR/main.txt" <<'EOF'
command list
command run top
top-toggle-attribution show
top-sort kind asc
top-sort profile asc
top-sort context desc
top-filter Monitor
top-clear-filter
top-filter service
top-clear-filter
top-filter buf-1
top-clear-filter
command run top sort kind
scroll 2
top-tick
key s m
key s m
key s p
key s p
key s n
EOF
run_ta_host main "$TA_DIR/main.txt"

# Live metadata change produces a windowed processes-update and a new frame.
TA_LIVE="$TA_DIR/live"
mkdir -p "$TA_LIVE/steps"
cp -R "$ROOT/logic-go/fixtures/procfs/attribution" "$TA_LIVE/procroot"
cp -R "$ROOT/logic-go/fixtures/attribution" "$TA_LIVE/attrib"
find "$TA_LIVE/attrib" -type d -exec chmod 700 {} +
find "$TA_LIVE/attrib" -type f -exec chmod 600 {} +
chmod 700 "$TA_LIVE/attrib"
"$GO_WRAPPER" --service socket --runtime-dir "$TA_LIVE/runtime" \
  --work "$TA_LIVE/work" --context-id ctx-host-top-attrib-live --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$TA_LIVE/procroot" --attrib-root "$TA_LIVE/attrib" \
  --proc-tick-ms 300 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TA_LIVE/svc.out" 2>"$TA_LIVE/svc.err" &
HLIVE_PID=$!
i=0
while [ ! -S "$TA_LIVE/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$HLIVE_PID" 2>/dev/null; then
    echo "test: top attribution live service exited early" >&2
    cat "$TA_LIVE/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TA_LIVE/runtime/context.sock" ] || {
  echo "test: top attribution live socket missing" >&2
  cat "$TA_LIVE/svc.err" >&2 || true
  exit 1
}
cat >"$TA_LIVE/live.txt" <<'EOF'
command run top
EOF
(
  mi=0
  while [ ! -f "$TA_LIVE/steps/step-01.ppm" ] && [ "$mi" -lt 500 ]; do
    sleep 0.02
    mi=$((mi + 1))
  done
  sleep 0.05
  node - "$TA_LIVE/attrib/work/profile-config.json" <<'NODE'
const Fs = require('fs')
const path = process.argv[2]
const cfg = JSON.parse(Fs.readFileSync(path, 'utf8'))
cfg.profile = 'Ops'
Fs.writeFileSync(path, JSON.stringify(cfg) + '\n')
NODE
) &
TA_MUT_PID=$!
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$TA_LIVE/runtime/context.sock" \
  --token-file "$TA_LIVE/runtime/token" \
  --host-token-file "$TA_LIVE/runtime/host-token" --role edit \
  --work "$TA_LIVE/work" --windowed-view --width 900 --height 420 \
  --script "$TA_LIVE/live.txt" --ppm-step-dir "$TA_LIVE/steps" \
  --exit-after-ms 1800 --ppm-final --ppm "$TA_LIVE/final.ppm" \
  >"$TA_LIVE/live.out" 2>"$TA_LIVE/live.err"
TA_LIVE_RC=$?
set -e
wait "$TA_MUT_PID" 2>/dev/null || true
if [ "$TA_LIVE_RC" -ne 0 ]; then
  echo "test: top attribution live host exited $TA_LIVE_RC" >&2
  cat "$TA_LIVE/live.out" "$TA_LIVE/live.err" >&2 || true
  cat "$TA_LIVE/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TA_LIVE/live.err" || {
  echo "test: top attribution live host missing ready stage" >&2
  cat "$TA_LIVE/live.err" >&2 || true
  exit 1
}

# Unauthorized edit (no host token) and read-only connections stay redacted:
# no attribution profiles/kinds/refs or sentinels may leak to the host.
cat >"$TA_DIR/deny.txt" <<'EOF'
command run top
EOF
run_ta_deny() {
  tag=$1
  role=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TA_SOCK" --token-file "$TA_TOKEN" \
    --role "$role" --work "$TA_WORK" --exit-after-ready --windowed-view \
    --width 900 --height 420 --script "$TA_DIR/deny.txt" \
    --ppm-step-dir "$TA_DIR/$tag-steps" --ppm "$TA_DIR/$tag.ppm" \
    >"$TA_DIR/$tag.out" 2>"$TA_DIR/$tag.err" "$@"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top attribution deny host $tag exited $rc" >&2
    cat "$TA_DIR/$tag.out" "$TA_DIR/$tag.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TA_DIR/$tag.err" || {
    echo "test: top attribution deny host $tag missing ready stage" >&2
    cat "$TA_DIR/$tag.err" >&2 || true
    exit 1
  }
}
run_ta_deny noauth edit
run_ta_deny readonly read-only --host-token-file "$TA_HOSTTOKEN"

TA_DIR="$TA_DIR" TA_LIVE="$TA_LIVE" \
TA_TOKEN_VALUE="$TA_TOKEN_VALUE" TA_HOSTTOKEN_VALUE="$TA_HOSTTOKEN_VALUE" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TA_DIR
const live = process.env.TA_LIVE
function fail(m) { console.error('test: top attribution ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readPpm(path) {
  const buf = Fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm ' + path)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function count(img, x0, y0, x1, y1, pred) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(img.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(img.w, x1); x++) {
      const i = (y * img.w + x) * 3
      if (pred(img.data[i], img.data[i + 1], img.data[i + 2])) n++
    }
  return n
}
function isBg(r, g, b) { return Math.abs(r - 30) <= 4 && Math.abs(g - 30) <= 4 && Math.abs(b - 30) <= 4 }
function isSel(r, g, b) { return Math.abs(r - 8) <= 4 && Math.abs(g - 62) <= 4 && Math.abs(b - 85) <= 4 }
const mainLines = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = mainLines.filter(l => l.startsWith('info script_step '))
check(steps.length >= 14, 'main script steps ' + steps.length)
for (const name of ['top sort kind', 'top sort profile', 'top sort context', 'top sort ref']) {
  check(mainLines.some(l => l.startsWith('info host_command_list ') &&
        l.includes('name="' + name + '"') && /modes=processes/.test(l)),
        'missing processes-scoped command ' + name)
  check(!mainLines.some(l => l.startsWith('info host_command_list ') &&
        l.includes('name="' + name + '"') && /modes=global/.test(l)),
        'command leaked global scope ' + name)
}
const views = mainLines.filter(l => l.startsWith('info service_processes view='))
check(views.length > 0, 'main host emitted no service_processes logs')
check(views.some(l => /available=1 /.test(l) && /state=ok /.test(l) && /row_count=9 /.test(l)),
  'attribution initial view missing rows=9: ' + views[0])
check(views.some(l => /sort_key=kind .*sort_dir=asc/.test(l)), 'host sort kind not applied')
check(views.some(l => /sort_key=profile .*sort_dir=asc/.test(l)), 'host sort profile not applied')
check(views.some(l => /sort_key=context .*sort_dir=desc/.test(l)), 'host sort context not applied')
check(views.some(l => /filtered_count=4 .*sort_key=context .*sort_dir=desc .*filter_set=1/.test(l)), 'filter Monitor count missing')
check(views.some(l => /filtered_count=2 .*sort_key=context .*sort_dir=desc .*filter_set=1/.test(l)), 'filter service/buf-1 count missing')
check(views.some(l => /filtered_count=9 /.test(l)), 'clear filter did not restore 9 rows')
check(mainLines.some(l => /host_processes action=sort source=(command|direct)/.test(l)),
  'host attribution sort action missing')
check(views.some(l => /sort_key=mem_pct .*sort_dir=desc/.test(l)), 'key s m attribution default desc missing')
check(views.some(l => /sort_key=mem_pct .*sort_dir=asc/.test(l)), 'key s m attribution toggle asc missing')
check(views.some(l => /sort_key=cpu_pct .*sort_dir=asc/.test(l)), 'key s p attribution toggle asc missing')
check(mainLines.filter(l => /host_processes action=sort source=key /.test(l)).length === 4,
  'attribution key chord sort count (s n must not sort)')
check(!mainLines.some(l => /window_request .*op=dir .*"action":"sort"/.test(l)),
  'attribution top chord leaked dir sort')
check(mainLines.some(l => /host_processes action=filter source=(script|prompt)/.test(l)),
  'host attribution filter action missing')

const stepDir = Path.join(dir, 'steps', 'main')
function stepFile(i) { return 'step-' + String(i).padStart(2, '0') + '.ppm' }
function findStep(sub, start) {
  for (let i = start || 0; i < steps.length; i++)
    if (steps[i].includes(sub)) return i + 1
  return 0
}
const openedStep = findStep('command=command run top')
const kindStep = findStep('command=top-sort kind asc', openedStep)
const profileStep = findStep('command=top-sort profile asc', kindStep)
const contextStep = findStep('command=top-sort context desc', profileStep)
const filterSteps = []
const clearSteps = []
for (let i = 0; i < steps.length; i++) {
  if (steps[ i ].includes('command=top-filter ')) filterSteps.push(i + 1)
  if (steps[ i ].includes('command=top-clear-filter')) clearSteps.push(i + 1)
}
const filterMonitorStep = filterSteps[ 0 ]
const clear1Step = clearSteps[ 0 ]
const filterServiceStep = filterSteps[ 1 ]
const clear2Step = clearSteps[ 1 ]
const filterBufStep = filterSteps[ 2 ]
const clear3Step = clearSteps[ 2 ]
const cmdSortKindStep = findStep('command=command run top sort kind', clear3Step)
check([openedStep, kindStep, profileStep, contextStep, filterMonitorStep, clear1Step,
       filterServiceStep, clear2Step, filterBufStep, clear3Step, cmdSortKindStep].every(x => x > 0),
      'missing attribution PPM step markers')
function differ(a, b) { return !Fs.readFileSync(Path.join(stepDir, stepFile(a)))
  .equals(Fs.readFileSync(Path.join(stepDir, stepFile(b)))) }
check(differ(openedStep, kindStep), 'sort kind did not change frame')
check(differ(kindStep, profileStep), 'sort profile did not change frame')
check(differ(profileStep, contextStep), 'sort context did not change frame')
check(differ(contextStep, filterMonitorStep), 'filter Monitor did not change frame')
check(differ(filterMonitorStep, clear1Step), 'clear filter did not change frame')
check(differ(clear1Step, filterServiceStep), 'filter service did not change frame')
check(differ(filterServiceStep, clear2Step), 'clear service filter did not change frame')
check(differ(clear2Step, filterBufStep), 'filter buf-1 did not change frame')
check(differ(clear3Step, cmdSortKindStep), 'command sort kind did not change frame')
const chordMemStep = findStep('command=key s m', cmdSortKindStep)
const chordMem2Step = findStep('command=key s m', chordMemStep)
const chordCpuStep = findStep('command=key s p', chordMem2Step)
const chordCpu2Step = findStep('command=key s p', chordCpuStep)
const chordUnboundStep = findStep('command=key s n', chordCpu2Step)
check([chordMemStep, chordMem2Step, chordCpuStep, chordCpu2Step, chordUnboundStep].every(x => x > 0),
  'missing attribution chord PPM step markers')
check(differ(chordMemStep, chordMem2Step), 'attribution s m toggle did not change frame')
check(differ(chordCpuStep, chordCpu2Step), 'attribution s p toggle did not change frame')
check(stepFile(chordMem2Step) && stepFile(chordCpu2Step), 'chord step PPM files missing')
const opened = readPpm(Path.join(stepDir, stepFile(openedStep)))
const rowH = 20
const headerRows = 8
const headerInk = count(opened, 0, 20, opened.w, 20 + headerRows * rowH,
  (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
const tableInk = count(opened, 0, 20 + headerRows * rowH, opened.w, opened.h - 20,
  (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
check(headerInk > 400, 'attribution summary/column header ink missing: ' + headerInk)
check(tableInk > 800, 'attribution table row ink missing: ' + tableInk)

// Live windowed update: metadata profile change redraws final frame.
const liveLines = Fs.readFileSync(Path.join(live, 'live.out'), 'utf8').split('\n')
const updates = liveLines.filter(l => l.startsWith('info service_event event=processes-update '))
check(updates.length >= 1, 'live attribution processes-update missing')
check(liveLines.some(l => /^info service_window mode=windowed schema=2 view_only=1$/.test(l)),
  'live attribution windowed negotiation missing')
check(liveLines.some(l => /service_processes view=.*available=1 .*state=ok /.test(l)),
  'live attribution ok view missing')
check(!Fs.readFileSync(Path.join(live, 'steps', 'step-01.ppm'))
  .equals(Fs.readFileSync(Path.join(live, 'final.ppm'))),
  'live attribution metadata change did not change frame')

// Secret/token/path non-leak across host logs and service logs.
const sentinel = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const fails = [ 'ATTRIB_TOKEN_SENTINEL', 'ATTRIB_HOSTTOKEN_SENTINEL',
                'ATTRIB_PASSWORD_SENTINEL', 'ATTRIB_PATH_SENTINEL', 'ATTRIB_LOG_SENTINEL',
                '/home/person', 'trich-opencode-monitor', 'buf-1' ]
for (const name of [ 'main.out', 'main.err', 'noauth.out', 'noauth.err',
                     'readonly.out', 'readonly.err', 'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  check(!t.includes(sentinel), 'sentinel leaked into ' + name)
  for (const f of fails)
    check(!t.includes(f), 'attribution metadata leaked ' + f + ' into ' + name)
  for (const secret of [ process.env.TA_TOKEN_VALUE, process.env.TA_HOSTTOKEN_VALUE ])
    if (secret) check(!t.includes(secret), 'token leaked into ' + name)
}
for (const name of [ 'live.out', 'live.err', 'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(live, name), 'utf8')
  check(!t.includes(sentinel), 'live sentinel leaked into ' + name)
  for (const f of fails)
    check(!t.includes(f), 'live attribution metadata leaked ' + f + ' into ' + name)
}
for (const f of Fs.readdirSync(stepDir).filter(x => x.endsWith('.ppm'))) {
  const t = Fs.readFileSync(Path.join(stepDir, f)).toString('latin1')
  check(!t.includes(sentinel), 'sentinel leaked into PPM ' + f)
}
// Unauthorized connections stay redacted with no attribution data.
for (const tag of [ 'noauth', 'readonly' ]) {
  const lines = Fs.readFileSync(Path.join(dir, tag + '.out'), 'utf8').split('\n')
  const rv = lines.filter(l => l.startsWith('info service_processes view='))
  check(rv.length > 0, tag + ': no redacted service_processes log')
  check(rv.every(l => /available=0 /.test(l) &&
        /reason=(capability_denied|processes_disabled) /.test(l)),
        tag + ': attribution service_processes not redacted')
  check(!lines.some(l => /service_processes view=.*available=1/.test(l)),
        tag + ': attribution data visible to unauthorized host')
  check(lines.some(l => /script_step .*command=command run top .*response_ok=0 response_code=capability_denied/.test(l)),
        tag + ': unauthorized top denial response missing')
}
console.log('  top attribution columns/summary/filter/sort/windowed-update/redaction PASS')
NODE

if [ -n "${HLIVE_PID:-}" ]; then
  kill -TERM "$HLIVE_PID" 2>/dev/null || true
  wait "$HLIVE_PID" 2>/dev/null || true
  HLIVE_PID=""
fi
if [ -n "${SVC_PID:-}" ]; then
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
fi

echo "test: PASS top attribution host UI under Weston"
