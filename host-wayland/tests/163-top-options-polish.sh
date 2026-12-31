#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 064 built-in top options/polish: top.* option schema values through the
# existing profile layers (sampling interval, sort defaults, command mode
# full/comm redacted, summary visibility, hidden columns, units), Options
# overlay display/toggle/set/delete/reset with validation, window-only bounded
# filter prompt history, expanded sort commands/keyboard/click parity, dynamic
# header geometry, theme/font/zoom and pending/prompt precedence, and
# secret/token non-leak in logs/PPM.
OP_DIR="$TMP/top-options"
OP_RUNTIME="$OP_DIR/runtime"
OP_WORK="$OP_DIR/work"
OP_SOCK="$OP_RUNTIME/context.sock"
OP_TOKEN="$OP_RUNTIME/token"
OP_HOSTTOKEN="$OP_RUNTIME/host-token"
OP_STEPS="$OP_DIR/steps"
OP_PROC="$OP_DIR/procroot"
OP_PROFILE="$OP_DIR/profile.json"
OP_SECRET='T163_OPTION_SECRET_4c9a'
mkdir -p "$OP_RUNTIME" "$OP_WORK" "$OP_STEPS"
chmod 700 "$OP_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$OP_PROC" 40
printf 'note\n' >"$OP_WORK/note.txt"

cat >"$OP_PROFILE" <<EOF
{"schema":"trich-init/v1","profile":"Monitor","options":{"top.intervalMs":500,"top.sort.field":"pid","top.sort.direction":"asc","top.commandMode":"comm","top.showPerCpu":false,"top.showMemLines":false,"top.hiddenColumns":["rss_bytes","shr_bytes"],"top.units":"bytes","auth.secret":"$OP_SECRET"},"option_meta":{"auth.secret":{"type":"str","source":"profile","shadowed":false,"sensitive":true,"layers":{"profile":true}},"top.commandMode":{"type":"str","default":"full","enum":["full","comm"],"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"comm"}},"top.hiddenColumns":{"type":"array","default":[],"items":["pid","user","pr","ni","virt_bytes","rss_bytes","shr_bytes","state","cpu_pct","mem_pct","time","comm","profile","context","kind","ref"],"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":["rss_bytes","shr_bytes"]}},"top.intervalMs":{"type":"int","min":100,"max":60000,"default":1000,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":500}},"top.showMemLines":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":false}},"top.showPerCpu":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":false}},"top.sort.direction":{"type":"str","enum":["asc","desc"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"asc"}},"top.sort.field":{"type":"str","enum":["cpu_pct","mem_pct","rss_bytes","pid","ppid","time","comm","state","user","pr","ni","virt_bytes","shr_bytes","threads","profile","context","kind","ref"],"default":"cpu_pct","source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"pid"}},"top.units":{"type":"str","enum":["human","bytes"],"default":"human","source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"bytes"}}},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$OP_PROFILE"

# Service consumes the same profile config (no explicit --proc-tick-ms so
# top.intervalMs=500 is the effective manual-tick interval).
"$GO_WRAPPER" --service socket --runtime-dir "$OP_RUNTIME" \
  --work "$OP_WORK" --context-id ctx-host-top-options --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$OP_PROC" --proc-manual-tick \
  --profile-config "$OP_PROFILE" \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$OP_DIR/svc.out" 2>"$OP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OP_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top options service exited early" >&2
    cat "$OP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OP_SOCK" ] || {
  echo "test: top options context socket missing" >&2
  cat "$OP_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$OP_HOSTTOKEN" ] || {
  echo "test: top options host-token missing" >&2
  cat "$OP_DIR/svc.err" >&2 || true
  exit 1
}
OP_TOKEN_VALUE=$(cat "$OP_TOKEN")
OP_HOSTTOKEN_VALUE=$(cat "$OP_HOSTTOKEN")

cat >"$OP_DIR/main.txt" <<'SCRIPT'
command list
command run top
top-tick
click active 1 2
click active 4 2
command run top sort time
command run top sort rss
command run top sort user
command run top sort state
command run options
options status
options select top.commandMode
key Enter
options status
key Enter
options select top.intervalMs
key Enter
options set top.intervalMs 50
options set top.intervalMs 250
options set top.hiddenColumns ["bogus"]
options set top.hiddenColumns []
options delete profile top.units
options set top.units "bytes"
options select top.showPerCpu
key Enter
options status
key Escape
command run top filter
text proc-102
key Enter
top-clear-filter
command run top filter
key s
key Escape
command run top filter
text proc-100
key Enter
top-clear-filter
command run top filter
key Up
key Up
key Down
key Enter
top-clear-filter
theme light
theme dark
command run zoom in
command run zoom out
key s
key Escape
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$OP_SOCK" --token-file "$OP_TOKEN" \
  --host-token-file "$OP_HOSTTOKEN" --role edit --work "$OP_WORK" \
  --profile-config "$OP_PROFILE" --exit-after-ready --windowed-view \
  --width 800 --height 400 --script "$OP_DIR/main.txt" \
  --ppm-step-dir "$OP_STEPS" --ppm "$OP_DIR/main.ppm" \
  >"$OP_DIR/main.out" 2>"$OP_DIR/main.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: top options host exited $rc" >&2
  cat "$OP_DIR/main.out" "$OP_DIR/main.err" >&2 || true
  tail -30 "$OP_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$OP_DIR/main.err" || {
  echo "test: top options host missing ready stage" >&2
  cat "$OP_DIR/main.err" >&2 || true
  exit 1
}

OP_DIR="$OP_DIR" OP_TOKEN_VALUE="$OP_TOKEN_VALUE" \
OP_HOSTTOKEN_VALUE="$OP_HOSTTOKEN_VALUE" OP_SECRET="$OP_SECRET" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.OP_DIR
function fail(m) { console.error('test: top options ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = []
let bucket = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    steps.push({ step: l, logs: bucket })
    bucket = []
  } else bucket.push(l)
}
steps.push({ step: 'end', logs: bucket })
function findStep(sub, from) {
  for (let i = from || 0; i < steps.length; i++)
    if (steps[i].step.includes(sub)) return i
  return -1
}
function logsOf(i) { return steps[i].logs }
const list = lines.filter(l => l.startsWith('info host_command_list '))
// Expanded sort commands are processes-scoped, existing s m/s p kept.
for (const name of [ 'top sort time', 'top sort rss', 'top sort user', 'top sort state' ]) {
  const l = list.find(x => x.includes('name="' + name + '"'))
  check(l, 'missing command ' + name)
  check(l.includes('modes=processes') && !l.includes('modes=global'),
    name + ' not processes-scoped: ' + l)
}
check(list.some(l => l.includes('name="top sort cpu"') && l.includes('key="s p"')),
  's p key lost')
check(list.some(l => l.includes('name="top sort mem"') && l.includes('key="s m"')),
  's m key lost')

const openIdx = findStep('command=command run top', 0)
check(openIdx >= 0, 'top open step missing')
const serviceViews = lines.filter(l => l.startsWith('info service_processes view='))
check(serviceViews.length > 0, 'no service_processes view logs')
check(/sort_key=pid sort_dir=asc /.test(serviceViews[0]),
  'top.sort.field/direction option defaults missing: ' + serviceViews[0].slice(0, 260))
check(/command_mode=comm /.test(serviceViews[0]),
  'top.commandMode option default missing: ' + serviceViews[0].slice(0, 260))
check(lines.some(l => /^info host_processes action=tick source=script ok=1/.test(l)),
  'tick action missing')
// Dynamic header geometry with showPerCpu=false + showMemLines=false:
// summary rows are 4 (title/Tasks/aggregate CPU/state), header row index 4.
check(lines.some(l => /^info host_processes_click kind=header column=pid hit=1 /.test(l)),
  'dynamic header click geometry missing')
check(!lines.some(l => /^info host_processes_click kind=(row|header) .* row=1|column=none/.test(l)),
  'summary row click unexpectedly hit process table')
// Expanded sort commands reach service with default directions in order.
const sortExpect = [
  [ 'time', 'time', 'desc' ],
  [ 'rss', 'rss_bytes', 'desc' ],
  [ 'user', 'user', 'asc' ],
  [ 'state', 'state', 'asc' ]
]
for (const [ cmd, key, dir ] of sortExpect) {
  const views = serviceViews.filter(l => new RegExp('sort_key=' + key + ' sort_dir=' + dir + ' ').test(l))
  check(views.length > 0, 'sort command did not set ' + key + '/' + dir)
  const cmdIdx = lines.findIndex(l => l.includes('host_command kind=execute command="top sort ' + cmd + '"'))
  check(cmdIdx >= 0, 'missing sort command execution ' + cmd)
}
// Options overlay: top.* entries, enum/interval editing, validation/reset.
check(lines.some(l => /^info options_open ok=1 active=1 /.test(l)), 'options open log missing')
for (const [ name, type ] of [
  [ 'top.intervalMs', 'int' ], [ 'top.hiddenColumns', 'array' ],
  [ 'top.commandMode', 'str' ], [ 'top.units', 'str' ],
  [ 'top.sort.field', 'str' ], [ 'top.sort.direction', 'str' ] ]) {
  check(lines.some(l => new RegExp('^info options_item .* name="' + name.replace('.', '\\.') + '" type=' + type + ' .*selected_scope=profile ').test(l)),
    'option row missing/invalid: ' + name)
}
check(lines.some(l => /^info options_item .* name="auth\.secret" type=str .*sensitive=1 /.test(l)),
  'sensitive option row missing')
check(lines.some(l => /^info options_toggle ok=1 action=toggle name="top\.commandMode" type=str changed=1/.test(l)),
  'top.commandMode enum toggle missing')
check(lines.some(l => /^info options_change action=set name="top\.commandMode" type=str scope=profile /.test(l)),
  'top.commandMode change log missing')
check(lines.some(l => /^info options_toggle ok=1 action=toggle name="top\.intervalMs" type=int changed=1/.test(l)),
  'top.intervalMs overlay step missing')
check(lines.some(l => /^info options_set ok=0 action=set name="top\.intervalMs" type=int .*reason=invalid_value /.test(l)),
  'invalid interval not rejected')
check(lines.some(l => /^info options_set ok=1 action=set name="top\.intervalMs" type=int / .test(l)),
  'valid interval set failed')
check(lines.some(l => /^info host_processes action=interval source=options ok=1 response_ok=1 /.test(l)),
  'top.intervalMs did not apply live to service')
check(lines.some(l => /^info options_set ok=0 action=set name="top\.hiddenColumns" type=array .*reason=invalid_value /.test(l)),
  'invalid hidden column not rejected')
check(lines.some(l => /^info options_set ok=1 action=set name="top\.hiddenColumns" type=array /.test(l)),
  'hidden columns reset failed')
check(lines.some(l => /^info options_delete ok=1 action=delete name="top\.units" type=str scope=profile /.test(l)),
  'top.units delete/reset missing')
check(lines.some(l => /^info options_set ok=1 action=set name="top\.units" type=str scope=profile /.test(l)),
  'top.units set missing')
check(lines.some(l => /^info options_toggle ok=1 action=toggle name="top\.showPerCpu" type=bool changed=1/.test(l)),
  'top.showPerCpu bool toggle missing')
// Filter history: prompt history entries are window-only, recalled with
// Up/Down, and text stays redacted in logs/script steps.
check(lines.some(l => /^info host_prompt .*kind=top-filter .*event=history/.test(l)),
  'top-filter history recall log missing')
check(!lines.some(l => /pending_sequence action=show seq="s" .*top_sort/.test(l) &&
                       l.includes('prompt')), 'pending prefix leaked into prompt')
check((lines.join('\n').match(/service_processes .*filter_set=1 /g) || []).length >= 3,
  'filter history recall did not reapply filters')
check(!/text="proc-10[02]"/.test(lines.join('\n')), 'filter text leaked into host logs')
check(!/command=top-filter proc-10/.test(lines.join('\n')), 'script step leaked filter text')
// Theme / zoom kept working globally with top open.
check(lines.some(l => /^info host_theme theme=light /.test(l)), 'light theme missing')
check(lines.some(l => /^info host_theme theme=dark /.test(l)), 'dark theme missing')
check(lines.some(l => /host_command kind=execute command="zoom in"/.test(l)),
  'zoom in missing')
// Pending s after prompt closed displays and clears.
check(lines.some(l => /^info pending_sequence action=show seq="s" context=service reason=top_sort/.test(l)),
  'pending s display missing')
check(lines.some(l => /^info pending_sequence action=clear seq="s" context=service reason=cancel/.test(l)),
  'pending s cancel clear missing')
// Frame geometry/visibility: PPM steps exist, top frame has ink, and resetting
// hidden columns changes the host-rendered top frame.
function readPpm(path) {
  const buf = Fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm magic ' + path)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
const stepFiles = Fs.readdirSync(Path.join(dir, 'steps')).filter(f => f.endsWith('.ppm')).sort()
check(stepFiles.length >= steps.length - 1, 'missing PPM steps ' + stepFiles.length + ' vs ' + (steps.length - 1))
function stepFile(i) { return 'step-' + String(i + 1).padStart(2, '0') + '.ppm' }
const openImg = readPpm(Path.join(dir, 'steps', stepFile(openIdx)))
let ink = 0
for (let i = 3; i + 2 < openImg.data.length; i += 3) {
  if (openImg.data[i] !== 30 || openImg.data[i + 1] !== 30 || openImg.data[i + 2] !== 30) ink++
}
check(ink > 800, 'top options open frame ink missing: ' + ink)
const closeIdx = lines.findIndex(l => /^info options_close action=close /.test(l))
check(closeIdx >= 0, 'options close log missing')
const closeSteps = lines.filter(l => l.startsWith('info script_step ')).length
check(stepFiles.length === closeSteps, 'PPM count mismatch ' + stepFiles.length + ' vs ' + closeSteps)
// Find the step whose script_step follows options_close (closing Escape).
let closeSubIdx = -1
for (let i = 0; i < lines.length; i++) {
  if (/^info options_close action=close /.test(lines[i])) {
    for (let j = i + 1; j < lines.length; j++) {
      if (lines[j].startsWith('info script_step ') && lines[j].includes('command=key Escape')) {
        closeSubIdx = Number((lines[j].match(/index=(\d+)/) || [])[1]) - 1
        break
      }
    }
    if (closeSubIdx >= 0) break
  }
}
check(closeSubIdx >= 0, 'options close step not found')
check(!Fs.readFileSync(Path.join(dir, 'steps', stepFile(openIdx)))
       .equals(Fs.readFileSync(Path.join(dir, 'steps', stepFile(closeSubIdx)))),
  'hidden columns/options reset did not change top frame')
// Secret/token non-leak across host/service logs and PPM files.
const sentinels = [ process.env.OP_SECRET, 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'cmdline-decoy' ]
for (const name of [ 'main.out', 'main.err', 'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  for (const s of sentinels)
    check(!t.includes(s), s + ' leaked into ' + name)
  check(!t.includes(process.env.OP_TOKEN_VALUE), 'service token leaked into ' + name)
  check(!t.includes(process.env.OP_HOSTTOKEN_VALUE), 'host token leaked into ' + name)
  check(!t.includes('proc-1000'), 'process comm/cmdline leaked into ' + name)
}
console.log('  top options/overlay validation/filter history/sort commands/dynamic geometry/PPM/non-leak PASS')
NODE

echo "test: PASS top options/polish under Weston"
