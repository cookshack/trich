#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Built-in top row detail overlay + owner-approved safe actions (todo 063):
# read-only bounded detail overlay (refresh/selection/scroll/close/missing),
# host-local copy PID/detail, y/n/Cancel confirmation for own-instance
# focus-session/open-log, stale selection revalidation, out-of-scope denial,
# bounded own log view with redaction, no destructive action reachability,
# and secret/token non-leak in logs/PPMs.
PA_DIR="$TMP/top-detail-actions"
PA_RUNTIME="$PA_DIR/runtime"
PA_WORK="$PA_DIR/work"
PA_SOCK="$PA_RUNTIME/context.sock"
PA_TOKEN="$PA_RUNTIME/token"
PA_HOSTTOKEN="$PA_RUNTIME/host-token"
PA_STEPS="$PA_DIR/steps"
PA_PROC="$PA_DIR/procroot"
PA_ATTR="$PA_DIR/attrib"
PA_PROFILE="$PA_DIR/profile.json"
mkdir -p "$PA_RUNTIME" "$PA_WORK" "$PA_STEPS"
chmod 700 "$PA_RUNTIME"
cp -R "$ROOT/logic-go/fixtures/procfs/attribution" "$PA_PROC"
cp -R "$ROOT/logic-go/fixtures/attribution" "$PA_ATTR"
find "$PA_ATTR" -type d -exec chmod 700 {} +
find "$PA_ATTR" -type f -exec chmod 600 {} +
chmod 700 "$PA_ATTR"
cat >"$PA_PROFILE" <<'PJSON'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PJSON

# Map attribution row session/buffer ref "buf-1" to the existing fixture Code
# session "ses_main" so focus-session can navigate to the existing own view.
# Add 30 children of pid 2001 to exercise bounded children + detail scrolling.
PA_ATTR="$PA_ATTR" PA_PROC="$PA_PROC" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const attr = process.env.PA_ATTR
const proc = process.env.PA_PROC
const sj = Path.join(attr, 'monitor', 'opencode', 'buffers', 'buf-1', 'server.json')
const cfg = JSON.parse(Fs.readFileSync(sj, 'utf8'))
cfg.buffer = 'ses_main'
cfg.buffer_id = 'ses_main'
Fs.writeFileSync(sj, JSON.stringify(cfg, null, 2) + '\n')
Fs.chmodSync(sj, 0o600)
function statLine(pid, comm, state, ppid, utime, stime, threads, starttime, rssPages) {
  const fields = [
    pid, `(${comm})`, state, ppid, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    utime, stime, 0, 0, 20, 0, threads, 0, starttime, 4194304, rssPages,
    18446744073709551615, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0
  ]
  return fields.join(' ')
}
for (let i = 0; i < 30; i++) {
  const pid = 3000 + i
  const comm = 'child-' + i
  const dir = Path.join(proc, String(pid))
  const st = 3000 + i
  Fs.mkdirSync(dir, { recursive: true })
  Fs.writeFileSync(Path.join(dir, 'stat'),
    statLine(pid, comm, 'S', 2001, 1, 1, 1, st, 2) + '\n')
  Fs.writeFileSync(Path.join(dir, 'statm'), '2 2 0 0 0 0 0\n')
  Fs.writeFileSync(Path.join(dir, 'status'),
    `Name:\t${comm}\nState:\tS (synthetic)\nVmRSS:\t 8 kB\n`)
  Fs.writeFileSync(Path.join(dir, 'comm'), comm + '\n')
  Fs.writeFileSync(Path.join(dir, 'environ'),
    'TRICH_SECRET_SHOULD_NOT_BE_READ=detail-actions-env-ENV-DECOY\n')
  Fs.writeFileSync(Path.join(dir, 'cmdline'),
    'child\u0000--password=TRICH_SECRET_SHOULD_NOT_BE_READ-cmdline-decoy\n')
}
NODE

# Own-instance runtime logs for the bounded read-only log overlay. Contents are
# only rendered into an ephemeral window buffer; markers must be redacted and
# no log text may be persisted or emitted on host/service stdout/stderr.
PA_RUNTIME="$PA_RUNTIME" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const rt = process.env.PA_RUNTIME
let lines = []
for (let i = 0; i < 40; i++)
  lines.push(`info safe_service_line_${i} ok=1`)
lines.splice(7, 0, 'info token=LOG_SECRET_SENTINEL password=LOG_SECRET_SENTINEL2')
Fs.writeFileSync(Path.join(rt, 'service.log'), lines.join('\n') + '\n', { mode: 0o600 })
lines = []
for (let i = 0; i < 28; i++)
  lines.push(`info safe_host_line_${i} ok=1`)
lines.splice(4, 0, 'info host-token=HOSTLOG_SECRET_SENTINEL secret=LOG_SECRET_SENTINEL')
Fs.writeFileSync(Path.join(rt, 'host.log'), lines.join('\n') + '\n', { mode: 0o600 })
NODE

"$GO_WRAPPER" --service socket --runtime-dir "$PA_RUNTIME" \
  --work "$PA_WORK" --context-id ctx-monitor --profile-config "$PA_PROFILE" \
  --role command --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --file-watch-interval 0 \
  --proc-root "$PA_PROC" --attrib-root "$PA_ATTR" \
  --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$PA_DIR/svc.out" 2>"$PA_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PA_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: detail actions service exited early" >&2
    cat "$PA_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PA_SOCK" ] || {
  echo "test: detail actions context socket missing" >&2
  cat "$PA_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$PA_HOSTTOKEN" ] || {
  echo "test: detail actions host-token missing" >&2
  cat "$PA_DIR/svc.err" >&2 || true
  exit 1
}
PA_TOKEN_VALUE=$(cat "$PA_TOKEN")
PA_HOSTTOKEN_VALUE=$(cat "$PA_HOSTTOKEN")

cat >"$PA_DIR/main.txt" <<'EOF'
command list
command run top
top-select id:2004:2504
top-detail
key Escape
top-select id:2001:2501
top-detail
top-detail scroll 8
top-detail scroll 4
key Escape
top-select id:2004:2504
top-copy pid
top-copy detail
clipboard status
top-focus-session
key n
top-focus-session
key Escape
top-focus-session
key y
command run top
top-select id:2004:2504
top-open-log
key y
top-log next
top-log scroll 5
top-log close
top-open-log
key c
top-select id:2006:2506
top-focus-session
top-open-log
top-select id:2004:2504
top-focus-session
top-select id:2001:2501
key y
top-select id:2006:2506
top-focus-session
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$PA_SOCK" --token-file "$PA_TOKEN" \
  --host-token-file "$PA_HOSTTOKEN" --role edit --work "$PA_WORK" \
  --profile-config "$PA_PROFILE" --exit-after-ready --windowed-view \
  --width 900 --height 560 --script "$PA_DIR/main.txt" \
  --ppm-step-dir "$PA_STEPS/main" --ppm "$PA_DIR/main.ppm" \
  >"$PA_DIR/main.out" 2>"$PA_DIR/main.err"
PA_RC=$?
set -e
if [ "$PA_RC" -ne 0 ]; then
  echo "test: detail actions host exited $PA_RC" >&2
  cat "$PA_DIR/main.out" "$PA_DIR/main.err" >&2 || true
  tail -40 "$PA_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$PA_DIR/main.err" || {
  echo "test: detail actions host missing ready stage" >&2
  cat "$PA_DIR/main.err" >&2 || true
  exit 1
}

# Live windowed refresh while detail overlay is open: tick changes rows/detail
# and redraws; vanished pid degrades cleanly without crashing or leaking.
cat >"$PA_DIR/live.txt" <<'EOF'
command run top
top-select id:2004:2504
top-detail
top-tick
EOF
(
  i=0
  while [ ! -f "$PA_STEPS/live/step-04.ppm" ] && [ "$i" -lt 500 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  sleep 0.05
  rm -rf "$PA_PROC/2004"
) &
PA_MUT_PID=$!
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$PA_SOCK" --token-file "$PA_TOKEN" \
  --host-token-file "$PA_HOSTTOKEN" --role edit --work "$PA_WORK" \
  --profile-config "$PA_PROFILE" --exit-after-ready --windowed-view \
  --width 900 --height 560 --script "$PA_DIR/live.txt" \
  --ppm-step-dir "$PA_STEPS/live" --ppm "$PA_DIR/live.ppm" \
  >"$PA_DIR/live.out" 2>"$PA_DIR/live.err"
PA_LIVE_RC=$?
set -e
wait "$PA_MUT_PID" 2>/dev/null || true
if [ "$PA_LIVE_RC" -ne 0 ]; then
  echo "test: detail actions live host exited $PA_LIVE_RC" >&2
  cat "$PA_DIR/live.out" "$PA_DIR/live.err" >&2 || true
  tail -40 "$PA_DIR/svc.err" >&2 || true
  exit 1
fi

# After vanishing pid 2004, re-issuing detail/action on the reconciled selection
# degrades cleanly and old captured pid+starttime action is a stale no-op.
cat >"$PA_DIR/stale.txt" <<'EOF'
command run top
top-select id:2001:2501
top-focus-session
top-select id:2006:2506
key y
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$PA_SOCK" --token-file "$PA_TOKEN" \
  --host-token-file "$PA_HOSTTOKEN" --role edit --work "$PA_WORK" \
  --profile-config "$PA_PROFILE" --exit-after-ready --windowed-view \
  --width 900 --height 560 --script "$PA_DIR/stale.txt" \
  --ppm-step-dir "$PA_STEPS/stale" --ppm "$PA_DIR/stale.ppm" \
  >"$PA_DIR/stale.out" 2>"$PA_DIR/stale.err"
PA_STALE_RC=$?
set -e
if [ "$PA_STALE_RC" -ne 0 ]; then
  echo "test: detail actions stale host exited $PA_STALE_RC" >&2
  cat "$PA_DIR/stale.out" "$PA_DIR/stale.err" >&2 || true
  tail -40 "$PA_DIR/svc.err" >&2 || true
  exit 1
fi
PA_DIR="$PA_DIR" PA_STEPS="$PA_STEPS" \
PA_TOKEN_VALUE="$PA_TOKEN_VALUE" PA_HOSTTOKEN_VALUE="$PA_HOSTTOKEN_VALUE" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const Net = require('net')
const dir = process.env.PA_DIR
function fail(m) { console.error('test: top detail actions ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function linesOf(name) {
  return Fs.readFileSync(Path.join(dir, name), 'utf8').split('\n')
}
function steps(lines) {
  const out = []
  let pending = []
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      out.push({ step: l, extra: pending })
      pending = []
    } else if (l.trim()) pending.push(l)
  }
  return out
}
const main = linesOf('main.out')
const ms = steps(main)
function findStep(sub, start) {
  for (let i = start || 0; i < ms.length; i++)
    if (ms[i].step.includes(sub)) return i
  return -1
}
function stepAt(sub, start) {
  const i = findStep(sub, start)
  check(i >= 0, 'missing step ' + sub)
  return i
}
function stepLogs(i) { return [ms[i].step, ...ms[i].extra].join('\n') }

// 1. Command list includes only approved safe top actions, never destructive.
check(main.some(l => /host_command_list .*name="top detail" .*modes=processes/.test(l)),
  'top detail command missing')
for (const cmd of ['top copy pid', 'top copy detail', 'top focus session', 'top open log',
                   'top signal'])
  check(main.some(l => l.includes('host_command_list ') && l.includes('name="' + cmd + '"') &&
    l.includes('modes=processes')), 'missing command ' + cmd)
for (const bad of ['top stop', 'top restart', 'top kill', 'top renice', 'top attach'])
  check(!main.some(l => l.includes('host_command_list ') && l.includes('name="' + bad + '"')),
    'destructive command reachable: ' + bad)

// 2. Capability advertised/negotiated for host window.
check(main.some(l => /^info service_process_actions granted=1$/.test(l)),
  'host process-actions capability not granted')
check(main.some(l => /^info service_processes mode=host granted=1$/.test(l)),
  'host processes view not granted')

// 3. Detail overlay open/close/scroll logs.
check(main.some(l => /host_processes_overlay action=detail-open source=script state=open/.test(l)),
  'detail overlay open log missing')
check(main.some(l => /host_processes_overlay action=detail-close source=key state=closed/.test(l)),
  'detail overlay key close log missing')
check(main.some(l => /host_processes_overlay action=detail-scroll source=script scroll=8/.test(l)),
  'detail overlay scroll log missing')

// 4. Copy is immediate host-local with no service request/confirm and no text leak.
const copyPidStep = findStep('command=top-copy pid')
const copyDetailStep = findStep('command=top-copy detail')
check(copyPidStep >= 0 && copyDetailStep >= 0, 'copy steps missing')
const copyLogs = stepLogs(copyPidStep) + '\n' + stepLogs(copyDetailStep)
check(/host_processes_action action=copy result=allowed ok=1/.test(copyLogs), 'copy allowed log missing')
check(/clipboard action=top-copy .*ok=1 bytes=/.test(copyLogs), 'clipboard copy path missing')
check(!/host_prompt active=1 kind=process-/.test(copyLogs), 'copy must not open confirmation')
check(!/window_request .*op=processes/.test(stepLogs(copyPidStep)), 'copy pid sent service request')
check(main.some(l => /^info clipboard action=status source=script bytes=[1-9]/.test(l)),
  'clipboard copy did not populate host clipboard')

// 5. Confirmation y/n/Cancel: No and Cancel are no-ops with no service request.
const fs1 = findStep('command=top-focus-session')
const fsNo = findStep('command=top-focus-session', fs1 + 1)
const fsCancel = findStep('command=top-focus-session', fsNo + 1)
check(fs1 >= 0 && fsNo >= 0 && fsCancel >= 0, 'focus-session confirm steps missing')
for (const [reqIdx, choice] of [[fs1, 'no'], [fsNo, 'cancel'], [fsCancel, 'yes']]) {
  const idx = reqIdx + 1
  const st = ms[idx]
  check(st && st.step.includes('command=key '), 'confirm key step missing at ' + idx)
  if (choice === 'yes')
    check(/host_prompt_dialog_action active=1 kind=process-focus-session action=submit choice=yes/.test(stepLogs(idx)),
      'focus confirm yes log missing')
  else
    check(new RegExp('host_prompt_dialog_action active=1 kind=process-focus-session action=cancel choice=' + choice)
      .test(stepLogs(idx)), 'confirm ' + choice + ' log missing')
  if (choice === 'yes') {
    check(/host_processes_action action=focus-session result=allowed ok=1/.test(stepLogs(idx)),
      'focus-session allowed log missing')
    check(/service_response .*ok=1/.test(stepLogs(idx)), 'focus-session service response missing')
  }
  else {
    check(!/host_processes_action action=focus-session result=allowed/.test(stepLogs(idx)),
      'confirm ' + choice + ' acted')
    check(/host_processes_action action=focus-session result=noop/.test(stepLogs(idx)),
      'confirm ' + choice + ' noop log missing')
    check(!/window_request .*op=processes/.test(stepLogs(idx)),
      'confirm ' + choice + ' sent processes request')
  }
}

// Prompt target/displays must never be logged with pid/comm (redacted target).
for (const l of main) {
  if (/host_prompt .*kind=process-(focus-session|open-log)/.test(l))
    check(!/target=pid \d/.test(l) && /target=<redacted>/.test(l), 'prompt target leaked pid/comm: ' + l)
}

// 6. Own log view: confirm yes opens bounded overlay, scroll/close work; cancel no.
const logReq = findStep('command=top-open-log')
check(logReq >= 0, 'open-log step missing')
const logYes = logReq + 1
check(/host_processes_overlay action=open-log source=prompt lines=\d+ bounded=1/.test(stepLogs(logYes)),
  'log overlay open missing')
check(/window_request .*op=processes/.test(stepLogs(logYes)), 'log overlay service action request missing')
check(/host_processes_overlay action=log-scroll source=script scroll=/.test(main.join('\n')),
  'log overlay scroll missing')
check(/host_processes_overlay action=log-close source=script state=closed/.test(main.join('\n')),
  'log overlay close missing')
const logCancelReq = findStep('command=top-open-log', logReq + 2)
check(logCancelReq >= 0, 'second open-log missing')
const logCancelKey = logCancelReq + 1
check(/host_prompt_dialog_action active=1 kind=process-open-log action=cancel choice=cancel/.test(stepLogs(logCancelKey)),
  'open-log cancel log missing')
check(/host_processes_action action=open-log result=noop/.test(stepLogs(logCancelKey)),
  'open-log cancel noop log missing')
check(!/host_processes_overlay action=open-log/.test(stepLogs(logCancelKey)),
  'open-log cancel opened overlay')

// 7. Out-of-scope target rows are disabled/denied without prompt or mutation.
// Script main line 30 selects id:2006:2506 (top-select args are redacted in logs).
const oosSel = 29
check(ms[oosSel] && ms[oosSel].step.includes('index=30 command=top-select <redacted>'),
  'out-of-scope select missing')
const oosFocusReq = oosSel + 1
check(/host_processes_action action=focus-session result=denied ok=0 response_ok=0 code=action_out_of_scope/.test(stepLogs(oosFocusReq)),
  'out-of-scope focus denial missing')
check(!/host_prompt active=1 kind=process-/.test(stepLogs(oosFocusReq)),
  'out-of-scope focus opened prompt')
const oosLogReq = oosFocusReq + 1
check(/host_processes_action action=open-log result=denied ok=0 response_ok=0 code=action_out_of_scope/.test(stepLogs(oosLogReq)),
  'out-of-scope open-log denial missing')
check(!/host_prompt active=1 kind=process-/.test(stepLogs(oosLogReq)),
  'out-of-scope open-log opened prompt')

// 8. Stale selection: confirmation was for row 2004, selection changed before y;
// no service request is sent and stale no-op is logged.
const staleFocusReq = findStep('command=top-focus-session', oosLogReq + 1)
check(staleFocusReq >= 0, 'stale focus request step missing')
// Script main line 35 changes selection while the y/n prompt is open.
const staleSel = staleFocusReq + 1
check(ms[staleSel] && ms[staleSel].step.includes('index=35 command=top-select <redacted>'),
  'stale selection-change step missing')
const staleKeyIdx = staleSel + 1
check(/host_prompt_dialog_action active=1 kind=process-focus-session action=submit choice=yes/.test(stepLogs(staleKeyIdx)),
  'stale confirm key should be yes on prompt')
check(/host_processes_action action=focus-session result=stale ok=0 response_ok=0 code=stale_row/.test(stepLogs(staleKeyIdx)),
  'stale confirm submit should be structured no-op: ' + stepLogs(staleKeyIdx).slice(-500))
check(!/window_request .*op=processes/.test(stepLogs(staleKeyIdx)),
  'stale confirm sent service request')

// Todo 104: removed process-detail key hint line never in visible/log render.
if (/Up\/Down\/Page scroll|d\/Escape close/.test(main.join('\n')))
  fail('removed process detail key hint leaked in log')
// 9. Live refresh detail overlay and vanished-row degradation.
const liveLines = linesOf('live.out')
check(liveLines.some(l => /service_processes .*available=1/.test(l)), 'live view log missing')
check(liveLines.some(l => /host_processes_overlay action=detail-open/.test(l)), 'live detail open missing')
check(!Fs.readFileSync(Path.join(process.env.PA_STEPS, 'live', 'step-02.ppm'))
  .equals(Fs.readFileSync(Path.join(process.env.PA_STEPS, 'live', 'step-03.ppm'))),
  'live detail overlay did not change frame')
check(!Fs.readFileSync(Path.join(process.env.PA_STEPS, 'live', 'step-03.ppm'))
  .equals(Fs.readFileSync(Path.join(process.env.PA_STEPS, 'live', 'step-04.ppm'))),
  'live tick did not refresh detail overlay frame')

// 10. No secrets/tokens/log contents in stdout/stderr/PPMs.
const svcLog = Fs.readFileSync(Path.join(dir, 'svc.err'), 'utf8') + '\n' +
               Fs.readFileSync(Path.join(dir, 'svc.out'), 'utf8')
const hostOut = main.join('\n') + '\n' +
  Fs.readFileSync(Path.join(dir, 'main.err'), 'utf8') + '\n' +
  Fs.readFileSync(Path.join(dir, 'live.out'), 'utf8') + '\n' +
  Fs.readFileSync(Path.join(dir, 'live.err'), 'utf8') + '\n' +
  Fs.readFileSync(Path.join(dir, 'stale.out'), 'utf8') + '\n' +
  Fs.readFileSync(Path.join(dir, 'stale.err'), 'utf8')
const forbidden = [
  'TRICH_SECRET_SHOULD_NOT_BE_READ', 'ENV-DECOY', 'cmdline-decoy',
  process.env.PA_TOKEN_VALUE, process.env.PA_HOSTTOKEN_VALUE,
  'LOG_SECRET_SENTINEL', 'HOSTLOG_SECRET_SENTINEL', 'LOG_SECRET_SENTINEL2',
  'safe_service_line_', 'safe_host_line_',
]
for (const [label, text] of [['host logs', hostOut], ['service logs', svcLog]]) {
  for (const f of forbidden)
    check(!text.includes(f), label + ' leaked ' + f)
}
// Log content/PID/comm must not appear in host action logs (only safe
// attribution kind/profile/context).
for (const l of main) {
  if (!l.startsWith('info host_processes_action ')) continue
  check(!/pid|comm=/.test(l), 'action log leaked pid/comm: ' + l)
  check(!/2004|2504|opencode/.test(l), 'action log leaked row identity: ' + l)
}
// Service audit logs are safe too (no PID/comm/cmdline).
for (const l of svcLog.split('\n')) {
  if (!l.includes('info process_action ')) continue
  check(!/pid=|comm=|cmdline|2004|2504|opencode/.test(l), 'service action log leaked row data: ' + l)
  check(/action=(focus-session|open-log|copy|stop|restart|kill|signal|renice|attach)/.test(l),
    'service action log malformed: ' + l)
}
check(svcLog.includes('info process_action action=focus-session decision=allowed ok=1'),
  'service focus-session audit log missing')
check(svcLog.includes('info process_action action=open-log decision=allowed ok=1'),
  'service open-log audit log missing')
check(hostOut.includes('info host_processes_action action=focus-session result=noop'),
  'host noop audit log missing')

// PPM evidence: detail overlay changes frame, scroll changes frame, log overlay
// changes frame, log scroll/close changes frame; no sentinels in pixel bytes.
function stepFile(i) { return 'step-' + String(i).padStart(2, '0') + '.ppm' }
function stepPath(i) { return Path.join(process.env.PA_STEPS, 'main', stepFile(i)) }
function differ(a, b) {
  return !Fs.readFileSync(stepPath(a)).equals(Fs.readFileSync(stepPath(b)))
}
const detailOpenStep = findStep('command=top-detail') + 1
const detailCloseKeyStep = detailOpenStep + 1
check(differ(detailOpenStep - 1, detailOpenStep), 'detail overlay did not change frame')
check(differ(detailOpenStep, detailCloseKeyStep), 'detail close did not change frame')
const detailScrollOpen = findStep('command=top-detail', detailCloseKeyStep + 1) + 1
const detailScrollStep = findStep('command=top-detail scroll 8') + 1
const detailScroll2 = findStep('command=top-detail scroll 4') + 1
check(differ(detailScrollOpen, detailScrollStep), 'detail scroll did not change frame')
check(differ(detailScrollStep, detailScroll2), 'second detail scroll did not change frame')
const logOpenStep = logReq + 2
const logNextStep = findStep('command=top-log next') + 1
check(logOpenStep > 0 && logNextStep > 0, 'log step numbers missing')
check(differ(logOpenStep - 1, logOpenStep), 'log overlay did not change frame')
check(differ(logOpenStep, logNextStep), 'log scroll did not change frame')
const logCloseStep = findStep('command=top-log close') + 1
check(differ(logNextStep, logCloseStep), 'log close did not change frame')
const ppmFiles = Fs.readdirSync(Path.join(process.env.PA_STEPS, 'main')).filter(f => f.endsWith('.ppm'))
for (const f of ppmFiles) {
  const b = Fs.readFileSync(Path.join(process.env.PA_STEPS, 'main', f)).toString('latin1')
  for (const s of ['TRICH_SECRET_SHOULD_NOT_BE_READ', 'LOG_SECRET_SENTINEL', 'HOSTLOG_SECRET_SENTINEL',
                   'safe_service_line_', 'safe_host_line_'])
    check(!b.includes(s), 'PPM leaked ' + s + ' in ' + f)
}
for (const f of Fs.readdirSync(Path.join(process.env.PA_STEPS, 'live')).filter(f => f.endsWith('.ppm'))) {
  const b = Fs.readFileSync(Path.join(process.env.PA_STEPS, 'live', f)).toString('latin1')
  check(!b.includes('TRICH_SECRET_SHOULD_NOT_BE_READ'), 'live PPM leaked sentinel')
}

// 11. Service-side destructive actions remain structured unsupported no-ops
// over an authorized host socket connection; no mutation/seq bump.
function socketReq(sockPath, reqs) {
  return new Promise((resolve, reject) => {
    const sock = Net.connect(sockPath)
    let buf = ''
    let idx = 0
    const out = []
    sock.setEncoding('utf8')
    sock.on('connect', () => sock.write(JSON.stringify(reqs[idx]) + '\n'))
    sock.on('data', chunk => {
      buf += chunk
      let nl
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, nl)
        buf = buf.slice(nl + 1)
        if (!line.trim()) continue
        out.push(JSON.parse(line))
        idx++
        if (idx < reqs.length) sock.write(JSON.stringify(reqs[idx]) + '\n')
        else { sock.end(); resolve(out) }
      }
    })
    sock.on('error', reject)
  })
}
;(async () => {
  const token = Fs.readFileSync(Path.join(dir, 'runtime', 'token'), 'utf8').trim()
  const hostToken = Fs.readFileSync(Path.join(dir, 'runtime', 'host-token'), 'utf8').trim()
  const sock = Path.join(dir, 'runtime', 'context.sock')
  const reqs = [
    { v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'edit', token, host_token: hostToken, capabilities: ['processes', 'process-actions'] },
    { v: 1, id: 'v', op: 'view' },
    { v: 1, id: 's', op: 'processes', action: 'select', row_id: '3000:3000' },
    { v: 1, id: 'q-seq', op: 'view' },
    { v: 1, id: 'kill', op: 'processes', action: 'kill', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'stop', op: 'processes', action: 'stop', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'restart', op: 'processes', action: 'restart', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'signal', op: 'processes', action: 'signal', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'renice', op: 'processes', action: 'renice', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'attach', op: 'processes', action: 'attach', row_id: '3000:3000', pid: 3000, starttime: 3000 },
    { v: 1, id: 'q-seq2', op: 'view' },
  ]
  const out = await socketReq(sock, reqs)
  const byId = Object.fromEntries(out.filter(x => x.type === 'response').map(x => [x.id, x]))
  check(byId.h && byId.h.ok === true && byId.h.process_actions_access &&
        byId.h.process_actions_access.granted === true, 'socket host action grant')
  for (const action of ['kill', 'stop', 'restart', 'renice', 'attach']) {
    const r = byId[action]
    check(r && r.ok === false && r.code === 'unsupported' && r.no_mutation === true &&
          r.policy === 'deferred' && r.action === action,
          'destructive ' + action + ' not refused: ' + JSON.stringify(r))
  }
  const fsig = byId['signal']
  check(fsig && fsig.ok === false && fsig.code === 'unsupported' &&
        fsig.no_mutation === true && fsig.policy === 'live_proc_required' &&
        fsig.reason === 'non_live_proc_root' && fsig.action === 'signal',
        'fixture-root signal not refused safely: ' + JSON.stringify(fsig))
  check(byId['q-seq'].seq === byId['q-seq2'].seq, 'destructive action mutated seq')
  const r2 = await socketReq(sock, [
    { v: 1, id: 'h2', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'edit', token, host_token: hostToken, capabilities: ['processes'] },
    { v: 1, id: 'f2', op: 'processes', action: 'focus-session', row_id: '3000:3000' },
  ])
  const m2 = Object.fromEntries(r2.filter(x => x.type === 'response').map(x => [x.id, x]))
  check(m2.h2.processes_access.granted === true && !m2.h2.negotiated_capabilities.includes('process-actions'),
    'view-only socket must not negotiate process-actions')
  check(m2.f2 && m2.f2.ok === false && m2.f2.code === 'capability_denied' &&
        m2.f2.capability === 'process-actions' && m2.f2.no_mutation === true,
        'view-only socket action denial mismatch: ' + JSON.stringify(m2.f2))
  const r3 = await socketReq(sock, [
    { v: 1, id: 'h3', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'read-only', token, host_token: hostToken, capabilities: ['processes', 'process-actions'] },
    { v: 1, id: 'k3', op: 'processes', action: 'kill' },
  ])
  const m3 = Object.fromEntries(r3.filter(x => x.type === 'response').map(x => [x.id, x]))
  check(m3.h3.processes_access.granted === false && m3.h3.process_actions_access.granted === false,
    'read-only capabilities must be denied')
  check(m3.k3 && m3.k3.ok === false && m3.k3.code === 'capability_denied' && m3.k3.role === 'read-only',
    'read-only destructive denial mismatch: ' + JSON.stringify(m3.k3))
})().catch(err => { fail(err && err.stack || err) })
console.log('  top detail overlay/actions copy/focus/log/confirm/stale/scope/denial/PPM PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS top detail overlay and safe actions host UI under Weston"
