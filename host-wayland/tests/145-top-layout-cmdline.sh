#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Built-in top procps-like multi-line summary/table layout and `c` full-command
# vs short-comm toggle (todo 120): header-row geometry (click/scroll/window),
# default full command with bounded/redacted cmdline, `c` key/command/script/
# A-x/describe-key discoverability, state preservation across actions, and
# no sentinel/token leaks in logs or PPMs.
TL_DIR="$TMP/top-layout-cmdline"
TL_RUNTIME="$TL_DIR/runtime"
TL_WORK="$TL_DIR/work"
TL_SOCK="$TL_RUNTIME/context.sock"
TL_TOKEN="$TL_RUNTIME/token"
TL_HOSTTOKEN="$TL_RUNTIME/host-token"
TL_STEPS="$TL_DIR/steps"
TL_PROC="$TL_DIR/procroot"
TL_PROFILE="$TL_DIR/profile.json"
mkdir -p "$TL_RUNTIME" "$TL_WORK" "$TL_STEPS"
chmod 700 "$TL_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$TL_PROC" 40
# Long + truncated fixture cmdline with secret-like arguments for redaction.
node - "$TL_PROC/1005/cmdline" <<'NODE'
const Fs = require('fs')
const path = process.argv[2]
Fs.writeFileSync(path,
  'proc-1005\u0000--token=TL_SENTINEL_TOKEN\u0000--password\nTL_SENTINEL_PASSWORD\u0000' +
  'https://user:TL_SENTINEL_URL@example.test/path\u0000' + 'x'.repeat(300))
NODE
# Long visible command for natural-width last column + horizontal scroll.
node - "$TL_PROC/1039/cmdline" <<'NODE'
const Fs = require('fs')
Fs.writeFileSync(process.argv[2], 'proc-1039\u0000--label=' + 'z'.repeat(120))
NODE
cat >"$TL_PROFILE" <<'EOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF

"$GO_WRAPPER" --service socket --runtime-dir "$TL_RUNTIME" \
  --work "$TL_WORK" --context-id ctx-host-top-layout-cmdline --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$TL_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TL_DIR/svc.out" 2>"$TL_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TL_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top layout service exited early" >&2
    cat "$TL_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TL_SOCK" ] || {
  echo "test: top layout context socket missing" >&2
  cat "$TL_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TL_HOSTTOKEN" ] || {
  echo "test: top layout host-token missing" >&2
  cat "$TL_DIR/svc.err" >&2 || true
  exit 1
}
TL_TOKEN_VALUE=$(cat "$TL_TOKEN")
TL_HOSTTOKEN_VALUE=$(cat "$TL_HOSTTOKEN")

cat >"$TL_DIR/main.txt" <<'EOF'
command list
command run top
click active 0 2
click active 7 2
click active 10 5
key c
key c
key C-x >
key C-x <
rawkey 46 down
rawkey 46 up
rawkey 46 down
rawkey 46 up
top-toggle-command comm
top-toggle-command full
command run top toggle command
command run top toggle command
key c
command run top sort pid
top-filter proc-10
top-clear-filter
top-move 3
top-tick
top-refresh
describe-key open
describe-key key c
scroll 2
key A-x
text top toggle
key Enter
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$TL_SOCK" --token-file "$TL_TOKEN" \
  --host-token-file "$TL_HOSTTOKEN" --role edit --work "$TL_WORK" \
  --profile-config "$TL_PROFILE" --exit-after-ready --windowed-view \
  --width 800 --height 520 --script "$TL_DIR/main.txt" \
  --ppm-step-dir "$TL_STEPS" --ppm "$TL_DIR/main.ppm" \
  >"$TL_DIR/main.out" 2>"$TL_DIR/main.err"
TL_RC=$?
set -e
if [ "$TL_RC" -ne 0 ]; then
  echo "test: top layout host exited $TL_RC" >&2
  cat "$TL_DIR/main.out" "$TL_DIR/main.err" >&2 || true
  tail -30 "$TL_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TL_DIR/main.err" || {
  echo "test: top layout host missing ready stage" >&2
  cat "$TL_DIR/main.err" >&2 || true
  exit 1
}

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

TL_DIR="$TL_DIR" TL_TOKEN_VALUE="$TL_TOKEN_VALUE" \
TL_HOSTTOKEN_VALUE="$TL_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TL_DIR
function fail(m) { console.error('test: top layout/cmdline ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const stepList = []
let bucket = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    stepList.push({ step: l, logs: bucket })
    bucket = []
  } else bucket.push(l)
}
check(stepList.length >= 28, 'main script step count ' + stepList.length)
function findStep(sub, start) {
  for (let i = start || 0; i < stepList.length; i++)
    if (stepList[i].step.includes(sub)) return i
  return -1
}
function stepLogs(i) { return stepList[i].logs }
// 1 command list carries top toggle command bound to c in processes mode only.
const listIdx = findStep('command=command list')
const cmdListLine = lines.find(l => l.startsWith('info host_command_list ') &&
  l.includes('name="top toggle command"'))
check(cmdListLine, 'top toggle command missing from command list')
check(/key="c" /.test(cmdListLine), 'top toggle command not bound to c: ' + cmdListLine)
check(/modes=processes/.test(cmdListLine) && !/modes=global/.test(cmdListLine),
  'top toggle command must be processes-scoped only: ' + cmdListLine)
const openIdx = findStep('command=command run top', listIdx + 1)
check(openIdx > 0, 'open top step missing')
const openLogs = stepLogs(openIdx)
check(openLogs.some(l => /service_processes .*available=1 .*state=ok /.test(l) &&
      /command_mode=full /.test(l) && /users=1 /.test(l) && /cpus=2 /.test(l)),
  'default full-command procps summary payload missing: ' +
  JSON.stringify(openLogs.filter(l => l.includes('service_processes')).slice(0, 2)))
check(openLogs.some(l => /service_processes .*row_start=0 /.test(l)),
  'initial table row_start 0 missing')
// 2 key c toggles full -> comm and back.
const key1 = findStep('command=key c', openIdx)
const key2 = findStep('command=key c', key1 + 1)
check(key1 > openIdx && key2 > key1, 'script key c steps missing')
check(stepLogs(key1).some(l => /host_processes action=toggle-command source=key ok=1 response_ok=1/.test(l)),
  'key c toggle action missing')
check(stepLogs(key1).some(l => /service_processes .*command_mode=comm /.test(l)),
  'key c did not switch to comm')
check(stepLogs(key2).some(l => /service_processes .*command_mode=full /.test(l)),
  'key c second toggle did not return full')
// 3-4 rawkey c (evdev 46) completes the real key path.
const raw1 = findStep('rawkey 46 down', key2)
const raw2 = findStep('rawkey 46 down', raw1 + 1)
check(raw1 > key2 && raw2 > raw1, 'rawkey c steps missing')
check(stepLogs(raw1).some(l => /host_processes action=toggle-command source=key ok=1 response_ok=1/.test(l)),
  'rawkey c did not invoke toggle-command')
check(stepLogs(raw1).some(l => /service_processes .*command_mode=comm /.test(l)),
  'rawkey c did not switch to comm')
check(stepLogs(raw2).some(l => /service_processes .*command_mode=full /.test(l)),
  'rawkey c second toggle did not return full')
// 5-6 script top-toggle-command comm/full.
const sComm = findStep('command=top-toggle-command comm', raw2 + 1)
const sFull = findStep('command=top-toggle-command full', sComm + 1)
check(sComm > raw2 && sFull > sComm, 'top-toggle-command script steps missing')
check(stepLogs(sComm).some(l => /host_processes action=toggle-command source=script ok=1 response_ok=1/.test(l)),
  'script top-toggle-command comm action missing')
check(stepLogs(sComm).some(l => /service_processes .*command_mode=comm /.test(l)),
  'script comm mode missing')
check(stepLogs(sFull).some(l => /service_processes .*command_mode=full /.test(l)),
  'script full mode missing')
// 7-8 command run top toggle command twice.
const cmd1 = findStep('command=command run top toggle command', sFull + 1)
const cmd2 = findStep('command=command run top toggle command', cmd1 + 1)
check(cmd1 > sFull && cmd2 > cmd1, 'top toggle command command steps missing')
for (const [idx, mode] of [ [ cmd1, 'comm' ], [ cmd2, 'full' ] ]) {
  check(stepLogs(idx).some(l => /host_processes action=toggle-command source=(command|direct) ok=1 response_ok=1/.test(l)),
    'command toggle action missing at ' + idx)
  check(stepLogs(idx).some(l => new RegExp('service_processes .*command_mode=' + mode + ' ').test(l)),
    'command toggle mode ' + mode + ' missing at ' + idx)
}
// 9 enter comm mode and preserve across sort/filter/move/tick/refresh/scroll.
const keepComm = findStep('command=key c', cmd2 + 1)
check(keepComm > cmd2, 'keep-comm key c step missing')
check(stepLogs(keepComm).some(l => /service_processes .*command_mode=comm /.test(l)),
  'keep-comm key c did not set comm')
for (const sub of [ 'command run top sort pid', 'top-filter <redacted>',
                    'top-clear-filter', 'top-move 3', 'top-tick', 'top-refresh', 'scroll 2' ]) {
  const idx = findStep('command=' + sub, keepComm + 1)
  check(idx > keepComm, 'state preservation step missing: ' + sub)
  check(stepLogs(idx).some(l => /service_processes .*command_mode=comm /.test(l)),
    'command_mode not preserved across ' + sub)
}
// Scroll uses header-aware geometry: row_start 2 with 8 header rows (2 CPUs).
const scrollIdx = findStep('command=scroll 2', keepComm + 1)
check(stepLogs(scrollIdx).some(l => /service_processes .*row_start=2 /.test(l)),
  'header-aware scroll row_start=2 missing: ' +
  JSON.stringify(stepLogs(scrollIdx).filter(l => l.includes('service_processes')).slice(0, 2)))
// describe-key c resolves processes-scoped command.
const dkKey = findStep('command=describe-key key c', keepComm + 1)
check(dkKey > 0, 'describe-key key c step missing')
check(stepLogs(dkKey).some(l => /^info describe_key key="c" command="top toggle command" desc="Toggle full command line vs short command" context="service" mode=processes found=1$/.test(l)),
  'describe-key c resolution missing: ' +
  JSON.stringify(stepLogs(dkKey).slice(0, 4)))
// A-x execute overlay finds top toggle command.
const axKey = findStep('command=key A-x', keepComm + 1)
const axEnter = findStep('command=key Enter', axKey + 1)
check(axKey > 0 && axEnter > axKey, 'A-x steps missing')
check(lines.some(l => l.startsWith('info execute_overlay ') &&
      /needle="top toggle"/.test(l) && l.includes('top toggle command')),
  'A-x overlay missing top toggle command')
check(stepLogs(axEnter).some(l => /host_processes action=toggle-command source=/.test(l)),
  'A-x top toggle command did not execute')
// Horizontal scroll exposes the naturally wide final COMMAND column in full mode.
const hsRight = findStep('command=key C-x >', key2 + 1)
const hsLeft = findStep('command=key C-x <', hsRight + 1)
check(hsRight > key2 && hsLeft > hsRight,
  'C-x >/< horizontal scroll steps missing')
const hsRightLog = stepLogs(hsRight).find(l =>
  /^info host_hscroll action=scroll right source=key .*moved=1 /.test(l))
check(hsRightLog, 'top C-x > did not move horizontally: ' +
  JSON.stringify(stepLogs(hsRight).filter(l => l.includes('host_hscroll'))))
const hsMax = Number((hsRightLog.match(/ max_x=(\d+) /) || [])[1])
check(hsMax > 100, 'top natural-width horizontal max_x too small: ' + hsRightLog)
check(stepLogs(hsLeft).some(l =>
      /^info host_hscroll action=scroll left source=key .*x=0 old_x=8 .*moved=1 /.test(l)),
  'top C-x < did not return to x=0')
// Header geometry clicks: summary rows are not header sort/row select;
// column header row 7 sorts pid; table row cell_row 10 selects row index 2.
const sumClick = findStep('command=click active 0 2', openIdx + 1)
const hdrClick = findStep('command=click active 7 2', openIdx + 1)
const rowClick = findStep('command=click active 10 5', openIdx + 1)
check(sumClick > 0 && hdrClick > 0 && rowClick > 0, 'click steps missing')
check(!stepLogs(sumClick).some(l => /host_processes_click|host_processes action=/.test(l)),
  'summary header row click should be inert')
check(stepLogs(hdrClick).some(l => /host_processes_click kind=header column=pid hit=1/.test(l)),
  'column header click at row 7 col 2 did not sort pid')
check(stepLogs(hdrClick).some(l => /host_processes action=sort/.test(l)),
  'header click sort action missing')
check(stepLogs(rowClick).some(l => /host_processes_click kind=row row=2 hit=1/.test(l)),
  'table row click at cell_row 10 did not select row 2: ' +
  JSON.stringify(stepLogs(rowClick).filter(l => l.includes('click'))))
check(stepLogs(rowClick).some(l => /host_processes action=select source=pointer/.test(l)),
  'row click select action missing')

// PPM evidence: procps multi-line summary block ink bands, column header,
// table rows, selection highlight, and full vs comm frame changes.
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
const stepFiles = Fs.readdirSync(Path.join(dir, 'steps')).filter(f => f.endsWith('.ppm')).sort()
check(stepFiles.length === stepList.length, 'PPM step count mismatch ' + stepFiles.length + ' vs ' + stepList.length)
function stepFile(i) { return 'step-' + String(i + 1).padStart(2, '0') + '.ppm' }
const opened = readPpm(Path.join(dir, 'steps', stepFile(openIdx)))
const rowH = 20
const contentTop = 25
const headerRows = 8
for (let i = 0; i < headerRows; i++) {
  const ink = count(opened, 0, contentTop + i * rowH, opened.w,
    contentTop + (i + 1) * rowH, (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
  check(ink > 100, 'procps summary/header row ' + i + ' ink missing: ' + ink)
}
const tableInk = count(opened, 0, contentTop + headerRows * rowH, opened.w,
  opened.h - 20, (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
check(tableInk > 600, 'process table row ink missing: ' + tableInk)
const commImg = readPpm(Path.join(dir, 'steps', stepFile(key1)))
check(!Fs.readFileSync(Path.join(dir, 'steps', stepFile(openIdx)))
       .equals(Fs.readFileSync(Path.join(dir, 'steps', stepFile(key1)))),
  'c toggle full->comm did not change frame')
check(count(commImg, 0, contentTop, commImg.w, commImg.h - 20, isSel) > 400,
  'selection highlight lost after c toggle')
check(!Fs.readFileSync(Path.join(dir, 'steps', stepFile(openIdx)))
       .equals(Fs.readFileSync(Path.join(dir, 'steps', stepFile(raw1)))),
  'rawkey c toggle did not change frame')
const scrollStepImg = readPpm(Path.join(dir, 'steps', stepFile(scrollIdx)))
check(!Fs.readFileSync(Path.join(dir, 'steps', stepFile(findStep('command=top-refresh', keepComm + 1))))
       .equals(Fs.readFileSync(Path.join(dir, 'steps', stepFile(scrollIdx)))),
  'scroll 2 did not change frame')
const preHscroll = Fs.readFileSync(Path.join(dir, 'steps', stepFile(hsRight - 1)))
const rightHscroll = Fs.readFileSync(Path.join(dir, 'steps', stepFile(hsRight)))
const leftHscroll = Fs.readFileSync(Path.join(dir, 'steps', stepFile(hsLeft)))
check(!preHscroll.equals(rightHscroll), 'horizontal scroll right did not change top frame')
check(leftHscroll.equals(preHscroll), 'horizontal scroll left did not restore top frame')

// Secret/token non-leak in logs and PPM bytes (redacted full command rendered).
const sentinels = [ 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'TL_SENTINEL_TOKEN',
                    'TL_SENTINEL_PASSWORD', 'TL_SENTINEL_URL', 'cmdline-decoy',
                    '--password=TRICH', '--token=TL_SENTINEL' ]
const token = process.env.TL_TOKEN_VALUE
const hostToken = process.env.TL_HOSTTOKEN_VALUE
for (const name of [ 'main.out', 'main.err', 'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  for (const s of sentinels)
    check(!t.includes(s), s + ' leaked into ' + name)
  check(!t.includes(token), 'service token leaked into ' + name)
  check(!t.includes(hostToken), 'host token leaked into ' + name)
  check(!t.includes('proc-1000'), 'process comm/cmdline leaked into ' + name)
}
for (const f of stepFiles) {
  const t = Fs.readFileSync(Path.join(dir, 'steps', f)).toString('latin1')
  for (const s of sentinels)
    check(!t.includes(s), s + ' leaked into PPM ' + f)
}
console.log('  top procps layout/multi-line header/click/scroll + c full-command toggle/redaction PASS')
NODE

echo "test: PASS top procps layout/full-command under Weston"
