#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 243. Bred `code subagents filter` in Code Assist: per-buffer Main-row glyph
# toggles between all lanes (`≡`) and running-only lanes (`▽`), filtering both
# Subagents and Subsessions, preserving the setting across lane switches and
# isolating other Code buffers; clickable glyph and host command paths.

F_DIR="$TMP/code-filter243"
F_RT="$F_DIR/runtime"
F_WORK="$F_DIR/work"
F_SOCK="$F_RT/context.sock"
F_TOKEN="$F_RT/token"
F_FIXTURE="$F_DIR/lanes.events.jsonl"
F_STEPS="$F_DIR/steps"
mkdir -p "$F_RT" "$F_WORK" "$F_STEPS"
chmod 700 "$F_RT"
printf 'package parser\n' >"$F_WORK/parser.go"
cat >"$F_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main code","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_r","name":"subagent","input":{"description":"running task","agent":"explore","prompt":"Run tests"},"metadata":{"sessionID":"ses_call_r"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_call_r","parentID":"ses_main","title":"running task","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_call_r"}}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_r","name":"subagent","content":[{"type":"text","text":"The subagent is working in the background."}],"metadata":{"sessionID":"ses_call_r","truncated":false}},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_d","name":"subagent","input":{"description":"done task","agent":"explore","prompt":"Done work"},"metadata":{"sessionID":"ses_call_d"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_call_d","parentID":"ses_main","title":"done task","agent":"explore"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_call_d"}}
{"type":"session.created","data":{"sessionID":"ses_adopt_r","parentID":"ses_main","title":"active sub","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_adopt_r"}}
{"type":"session.created","data":{"sessionID":"ses_adopt_d","parentID":"ses_main","title":"finished sub","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_adopt_d"}}
{"type":"session.created","data":{"sessionID":"ses_main2","title":"Second code","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main2"}}
{"type":"session.created","data":{"sessionID":"ses_other_r","parentID":"ses_main2","title":"other running","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_other_r"}}
{"type":"session.created","data":{"sessionID":"ses_other_d","parentID":"ses_main2","title":"other done","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_other_d"}}
{"type":"permission.asked","data":{"id":"perm_sep243","sessionID":"ses_main","action":"edit","resources":["parser.go"]}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$F_RT" --work "$F_WORK" \
  --context-id ctx-host-code-filter243 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$F_FIXTURE" \
  >"$F_DIR/svc.out" 2>"$F_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$F_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 243 service exited early" >&2
    cat "$F_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$F_SOCK" ] || {
  echo "test: 243 service socket missing" >&2
  cat "$F_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$F_DIR/script.txt" <<'EOF'
assist on
focus ses_main
assist sections
assist geometry
assist footer
assist row main 0 0
assist sections
assist footer
assist status
assist row subagents 0
assist sections
assist row main 0
assist sections
focus ses_main2
assist sections
assist footer
command run code subagents filter
assist sections
focus ses_main
assist sections
assist footer
command run code subagents filter
assist sections
assist row main 0 0
assist sections
command run code subagents filter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$F_SOCK" --token-file "$F_TOKEN" --role edit \
  --exit-after-ready --script "$F_DIR/script.txt" \
  --ppm "$F_DIR/code-filter.ppm" --ppm-step-dir "$F_STEPS" \
  --width 800 --height 400 --no-syntax \
  >"$F_DIR/out" 2>"$F_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 243 host exited $rc" >&2
  cat "$F_DIR/out" "$F_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$F_DIR/err" || {
  echo "test: 243 host missing ready stage" >&2
  cat "$F_DIR/err" >&2 || true
  exit 1
}
node - "$F_DIR/out" "$F_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 243 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secLogs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const snapshots = []
for (const s of secLogs) {
  if (s.key === 'main')
    snapshots.push({ main: s, subagents: null, subsessions: null })
  else if (s.key === 'subagents' && snapshots.length)
    snapshots[snapshots.length - 1].subagents = s
  else if (s.key === 'subsessions' && snapshots.length)
    snapshots[snapshots.length - 1].subsessions = s
}
if (snapshots.length !== 9) fail('unexpected Assist snapshot count: ' + snapshots.length)
function expectSnap(i, subRows, subsRows, mainCurrent, subCurrent, subsCurrent, desc) {
  const s = snapshots[i]
  if (!s || !s.main || !s.subagents || !s.subsessions) fail('missing snapshot ' + i + ' ' + desc)
  if (s.main.rows !== '1') fail('main rows mismatch at ' + i + ': ' + JSON.stringify(s.main))
  if (s.subagents.rows !== String(subRows))
    fail('subagents rows expected ' + subRows + ' at ' + i + ' (' + desc + '): ' + JSON.stringify(s.subagents))
  if (s.subsessions.rows !== String(subsRows))
    fail('subsessions rows expected ' + subsRows + ' at ' + i + ' (' + desc + '): ' + JSON.stringify(s.subsessions))
  if (s.main.current !== String(mainCurrent))
    fail('main current expected ' + mainCurrent + ' at ' + i + ': ' + JSON.stringify(s.main))
  if (s.subagents.current !== String(subCurrent))
    fail('subagents current expected ' + subCurrent + ' at ' + i + ': ' + JSON.stringify(s.subagents))
  if (s.subsessions.current !== String(subsCurrent))
    fail('subsessions current expected ' + subsCurrent + ' at ' + i + ': ' + JSON.stringify(s.subsessions))
}
// 0 initial all lanes; 1 after glyph click active only; 2 active lane current;
// 3 back on Main; 4 second buffer unaffected; 5 command narrows second buffer;
// 6 switching to first buffer preserves its filter; 7 command restores all;
// 8 glyph click turns it on again.
expectSnap(0, 2, 2, 0, -1, -1, 'initial all')
expectSnap(1, 1, 1, 0, -1, -1, 'glyph active-only')
expectSnap(2, 1, 1, -1, 0, -1, 'active child lane selected')
expectSnap(3, 1, 1, 0, -1, -1, 'back to main')
expectSnap(4, 0, 2, 0, -1, -1, 'second buffer default all')
expectSnap(5, 0, 1, 0, -1, -1, 'command active-only second buffer')
expectSnap(6, 1, 1, 0, -1, -1, 'first buffer filter preserved')
expectSnap(7, 2, 2, 0, -1, -1, 'command restores all')
expectSnap(8, 1, 1, 0, -1, -1, 'glyph click on again')

// Code Main/Subagents/Subsessions are one list: no 1px body borders between
// them, and there is no duplicate Pending section/separator rule.
const geom = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
if (!geom.length) fail('missing Code Assist geometry')
const snap0 = snapshots[0]
const mainRow = Number(snap0.main.first_row_line)
const subFirst = Number(snap0.subagents.first_row_line)
const subsFirst = Number(snap0.subsessions.first_row_line)
for (const line of [ mainRow, subFirst, subFirst + 1, subsFirst, subsFirst + 1 ]) {
  const g = geom.find(r => Number(r.line) === line)
  if (!g || g.border_y !== '-1') fail('code lane row missing/no-border at line ' + line + ': ' + JSON.stringify(g))
}
if (geom.some(g => g.kind === 'section' && g.top_border_y !== '-1' && Number(g.top_border_h) > 0))
  fail('unexpected top separator rule in Code Assist without Pending: ' +
    JSON.stringify(geom.filter(g => g.kind === 'section')))
if (lines.some(l => /Assist Code: .*Pending/.test(l)))
  fail('removed Pending section still in Code Assist summary')

const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(fields)
  .filter(c => c.action === 'code-subagents-filter')
if (!cells.length) fail('missing filter cell logs')
if (!cells.every(c => c.section === 'main' && c.visible === '1' && c.cols === '1'))
  fail('filter cell must be visible on Main: ' + JSON.stringify(cells))
const offCell = cells.find(c => c.style === 'filter-off')
const onCell = cells.find(c => c.style === 'filter-on')
if (!offCell || !onCell) fail('filter-off/filter-on styles missing: ' + JSON.stringify(cells))
const stateCells = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(fields)
  .filter(c => c.style === 'lane-state')
if (!stateCells.length || stateCells.some(c => c.action !== 'none' || c.visible !== '1'))
  fail('lane state icon cells missing or actionable: ' + JSON.stringify(stateCells))

const actions = lines.filter(l => l.startsWith('info host_assist_action ') && /kind=code-subagents-filter /.test(l)).map(fields)
const results = actions.map(a => a.result).join(',')
if (!results.includes('on') || !results.includes('off'))
  fail('filter action logs missing on/off: ' + results)
if (actions.some(a => a.ok !== '1' || a.no_mutation !== '0'))
  fail('filter action must be service-backed with no_mutation=0: ' + JSON.stringify(actions))
if (!actions.some(a => a.kind === 'code-subagents-filter' && a.result === 'on' && a.index === '0'))
  fail('glyph cell action log missing: ' + JSON.stringify(actions))
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code /.test(l)))
  fail('Code Assist logs missing')

fs.writeFileSync(Path.join(dir, 'pointer.txt'), [
  'assist on',
  'focus ses_main',
  'assist sections',
  'cursor-probe ' + ((Number(offCell.x0) + Number(offCell.x1)) / 2).toFixed(3) + ' ' + offCell.y,
  'click-at ' + ((Number(offCell.x0) + Number(offCell.x1)) / 2).toFixed(3) + ' ' + offCell.y,
  'assist sections',
  'assist footer',
].join('\n') + '\n')
console.log('  Code subagents filter state/commands/cell assertions PASS')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$F_SOCK" --token-file "$F_TOKEN" --role edit \
  --exit-after-ready --script "$F_DIR/pointer.txt" \
  --ppm "$F_DIR/pointer.ppm" --ppm-step-dir "$F_DIR/steps-pointer" \
  --width 800 --height 400 --no-syntax \
  >"$F_DIR/pointer.out" 2>"$F_DIR/pointer.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 243 pointer host exited $rc" >&2
  cat "$F_DIR/pointer.out" "$F_DIR/pointer.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$F_DIR/pointer.err" || {
  echo "test: 243 pointer host missing ready stage" >&2
  cat "$F_DIR/pointer.err" >&2 || true
  exit 1
}
node - "$F_DIR/pointer.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 243 pointer ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
if (!lines.some(l => /^info host_assist action=click in_sidebar=1 consumed=1 source=pointer /.test(l)))
  fail('sidebar pointer click not consumed')
if (!lines.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('pointer cursor over filter cell missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=code-subagents-filter .* result=on ok=1 no_mutation=0$/.test(l)))
  fail('pointer filter click log missing: ' + JSON.stringify(lines.filter(l => l.startsWith('info host_assist_action'))))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const last = {}
for (const s of secs) last[s.key] = s
if (last.subagents?.rows !== '1' || last.subsessions?.rows !== '1')
  fail('pointer filter did not hide finished lanes: ' + JSON.stringify(last))
const cell = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(fields)
  .filter(c => c.action === 'code-subagents-filter').pop()
if (!cell || cell.style !== 'filter-on')
  fail('pointer filter cell did not flip to filter-on: ' + JSON.stringify(cell))
if (lines.some(l => /^info window_event .*set-point/.test(l)))
  fail('sidebar filter click leaked into editor set-point')
console.log('  Code subagents filter pointer click assertions PASS')
NODE
check_ppm_ink "$F_DIR/code-filter.ppm" 800 400 50
check_ppm_ink "$F_DIR/pointer.ppm" 800 400 50
echo "test: PASS 243 Code Assist active subagents filter"
