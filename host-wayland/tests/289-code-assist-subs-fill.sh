#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 289. Code Assist sub list grows past the old 6-row window when the sidebar
# has spare height (including past the old 32-row cache cap), keeps the old
# 6-row floor in cramped panes, and shows draggable per-list scrollbars.

F_DIR="$TMP/code-assist-subs-fill289"
F_RT="$F_DIR/runtime"
F_WORK="$F_DIR/work"
F_SOCK="$F_RT/context.sock"
F_TOKEN="$F_RT/token"
F_FIXTURE="$F_DIR/lanes.events.jsonl"
mkdir -p "$F_RT" "$F_WORK"
chmod 700 "$F_RT"
cat >"$F_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main code","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
FIX
i=1
while [ "$i" -le 40 ]; do
  printf '%s\n' \
    "{\"type\":\"session.tool.called\",\"data\":{\"sessionID\":\"ses_main\",\"assistantMessageID\":\"msg_1\",\"id\":\"call_$i\",\"name\":\"subagent\",\"input\":{\"description\":\"task $i\",\"agent\":\"explore\",\"prompt\":\"Work $i\"},\"metadata\":{\"sessionID\":\"ses_sub_$i\"}},\"created\":1700000000000}" \
    "{\"type\":\"session.created\",\"data\":{\"sessionID\":\"ses_sub_$i\",\"parentID\":\"ses_main\",\"title\":\"task $i\",\"agent\":\"explore\"}}" \
    "{\"type\":\"session.execution.succeeded\",\"data\":{\"sessionID\":\"ses_sub_$i\"}}" >>"$F_FIXTURE"
  i=$((i + 1))
done
i=1
while [ "$i" -le 8 ]; do
  printf '%s\n' \
    "{\"type\":\"session.created\",\"data\":{\"sessionID\":\"ses_adopt_$i\",\"parentID\":\"ses_main\",\"title\":\"adopted $i\",\"agent\":\"build\"}}" \
    "{\"type\":\"session.execution.succeeded\",\"data\":{\"sessionID\":\"ses_adopt_$i\"}}" >>"$F_FIXTURE"
  i=$((i + 1))
done

"$GO_WRAPPER" --service socket --runtime-dir "$F_RT" --work "$F_WORK" \
  --context-id ctx-host-assist-subs-fill289 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$F_FIXTURE" \
  >"$F_DIR/svc.out" 2>"$F_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$F_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 289 service exited early" >&2
    cat "$F_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$F_SOCK" ] || {
  echo "test: 289 service socket missing" >&2
  cat "$F_DIR/svc.err" >&2 || true
  exit 1
}

run_host() {
  h_name=$1
  h_height=$2
  h_script=$3
  h_ppm=$4

  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$F_SOCK" --token-file "$F_TOKEN" --role edit \
    --exit-after-ready --script "$h_script" --ppm "$h_ppm" \
    --width 800 --height "$h_height" --no-syntax \
    >"$F_DIR/$h_name.out" 2>"$F_DIR/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 289 $h_name host exited $h_rc" >&2
    cat "$F_DIR/$h_name.out" "$F_DIR/$h_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$F_DIR/$h_name.err" || {
    echo "test: 289 $h_name host missing ready stage" >&2
    cat "$F_DIR/$h_name.err" >&2 || true
    exit 1
  }
}

cat >"$F_DIR/main.txt" <<'EOF'
assist on
focus ses_main
assist sections
assist geometry
assist scroll-section subagents bottom
assist sections
assist geometry
EOF
run_host main 600 "$F_DIR/main.txt" "$F_DIR/main.ppm"

node - "$F_DIR/main.out" "$F_DIR/main.ppm" "$F_DIR/click.txt" "$F_DIR/drag.txt" <<'NODE'
const fs = require('fs')
const [outPath, ppmPath, clickPath, dragPath] = process.argv.slice(2)
const lines = fs.readFileSync(outPath, 'utf8').split('\n')
function fail(m) { console.error('test: 289 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secLogs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const main = secLogs.filter(s => s.key === 'main')
const subs = secLogs.filter(s => s.key === 'subagents')
const ssubs = secLogs.filter(s => s.key === 'subsessions')
if (main.length !== 2 || subs.length !== 2 || ssubs.length !== 2)
  fail('expected two section snapshots, got ' + JSON.stringify({ main: main.length, subs: subs.length, ssubs: ssubs.length }))
const initial = subs[0]
const scrolled = subs[1]
const initSess = ssubs[0]
if (initial.rows !== '40' || initial.window !== '9' || initial.shown !== '9' || initial.scroll !== '0')
  fail('initial subagents list should grow past 6 to 9: ' + JSON.stringify(initial))
if (Number(initial.window) <= 6 || Number(initial.window) > Number(initial.rows))
  fail('initial subagents window not grown: ' + JSON.stringify(initial))
if (initial.scrollbar !== '1')
  fail('overflowing subagents section missing scrollbar flag: ' + JSON.stringify(initial))
if (initSess.rows !== '8' || initSess.window !== '8' || initSess.shown !== '8' || initSess.scrollbar !== '0')
  fail('subsessions list should show all 8 rows with no bar: ' + JSON.stringify(initSess))
if (scrolled.scroll !== String(Number(scrolled.rows) - Number(scrolled.window)) ||
    scrolled.scroll !== '31')
  fail('scrolled subagents list did not reach max scroll: ' + JSON.stringify(scrolled))
if (scrolled.shown !== '9' || scrolled.window !== '9')
  fail('scrolled subagents window changed: ' + JSON.stringify(scrolled))
const summaries = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).map(fields)
if (summaries.length !== 2) fail('expected two geometry summaries, got ' + summaries.length)
const initialGeom = summaries[0]
const viewport = Number(initialGeom.bottom_y) - Number(initialGeom.origin_y)
if (Number(initialGeom.content_height) > viewport)
  fail('initial content should fit viewport: ' + JSON.stringify(initialGeom))
if (initialGeom.scroll_max !== '0' || initialGeom.scroll_top !== '0')
  fail('initial assist should not need whole-sidebar scroll: ' + JSON.stringify(initialGeom))
const geomLines = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
const lastRows = geomLines.filter(g => g.section === '1').map(g => Number(g.row))
if (!lastRows.includes(39))
  fail('subagents rows past old 32-row cap not reachable; rows=' + JSON.stringify(lastRows))
const sbx = Number(initial.sb_x), sbx1 = Number(initial.sb_x1)
if (!(sbx < sbx1 && Number(initial.sb_hit_x) <= sbx && sbx1 <= Number(initial.sb_hit_x1)))
  fail('subagents scrollbar geometry invalid: ' + JSON.stringify(initial))
if (!(Number(initial.sb_thumb_h) > 0 &&
      Number(initial.sb_thumb_y) >= Number(initial.sb_y) &&
      Number(initial.sb_thumb_y) + Number(initial.sb_thumb_h) <= Number(initial.sb_y1)))
  fail('subagents scrollbar thumb outside track: ' + JSON.stringify(initial))

// PPM: the overflowing subagents band draws a distinct track and thumb; the
// non-overflowing subsessions band has no bar in the same gutter column.
function readPpm(path) {
  const buf = fs.readFileSync(path)
  let p = 0
  const tok = () => { while (p < buf.length && /\s/.test(String.fromCharCode(buf[p]))) p++; let s=''; while (p < buf.length && !/\s/.test(String.fromCharCode(buf[p]))) s+=String.fromCharCode(buf[p++]); return s }
  if (tok() !== 'P6') fail('bad ppm magic')
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm maxval')
  while (p < buf.length && /\s/.test(String.fromCharCode(buf[p]))) p++
  const px = (x, y) => { const i = p + (y * w + x) * 3; return [buf[i], buf[i+1], buf[i+2]].join(',') }
  return { w, h, px }
}
const ppm = readPpm(ppmPath)
const barX = Math.floor((Number(scrolled.sb_x) + Number(scrolled.sb_x1)) / 2)
const thumbMid = Number(scrolled.sb_thumb_y) + Math.floor(Number(scrolled.sb_thumb_h) / 2)
const trackY = Number(scrolled.sb_thumb_y) > Number(scrolled.sb_y) + 4
  ? Math.floor((Number(scrolled.sb_y) + Number(scrolled.sb_thumb_y)) / 2)
  : Number(scrolled.sb_y) + 2
const outsideX = Number(initialGeom.inner_x1)
if (ppm.px(barX, thumbMid) === ppm.px(barX, trackY))
  fail('PPM bar thumb and track colors are not distinct')
if (ppm.px(barX, thumbMid) === ppm.px(outsideX, thumbMid) &&
    ppm.px(barX, trackY) === ppm.px(outsideX, trackY))
  fail('PPM scrollbar not drawn in right gutter')

const x = barX
const thumbCenter = Number(initial.sb_thumb_y) + Math.floor(Number(initial.sb_thumb_h) / 2)
const trackClickY = Number(initial.sb_y1) - 20
const dragMoveY = Number(initial.sb_y) + Math.floor((Number(initial.sb_y1) - Number(initial.sb_y)) / 2)
fs.writeFileSync(clickPath, [
  'focus ses_main',
  'assist on',
  `click-at ${x} ${trackClickY}`,
  'assist sections',
].join('\n') + '\n')
fs.writeFileSync(dragPath, [
  'focus ses_main',
  'assist on',
  `pointer-enter ${x} ${thumbCenter}`,
  `pointer-down ${x} ${thumbCenter}`,
  `pointer-move ${x} ${dragMoveY}`,
  `pointer-up ${x} ${dragMoveY}`,
  'assist sections',
].join('\n') + '\n')
console.log('  Code Assist sub list grow/fit/scrollbar geometry PASS')
NODE

run_host click 600 "$F_DIR/click.txt" "$F_DIR/click.ppm"
node - "$F_DIR/click.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 289 click ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const sb = lines.filter(l => l.startsWith('info host_scrollbar ')).map(fields)
if (!sb.some(f => f.action === 'track' && f.source === 'pointer' &&
    f.target === 'assist-section' && f.pane === 'subagents' &&
    f.moved === '1' && Number(f.pos) > 0))
  fail('scrollbar track click did not scroll subagents: ' + JSON.stringify(sb))
if (lines.some(l => /^info host_assist action=click /.test(l)))
  fail('scrollbar track click leaked to Assist row click')
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const sub = secs.filter(s => s.key === 'subagents').pop()
const pos = sb.find(f => f.target === 'assist-section' && f.action === 'track').pos
if (!sub || sub.scroll !== pos || sub.shown !== sub.window)
  fail('track click did not persist section scroll: ' + JSON.stringify(sub))
if (sub.scrollbar !== '1')
  fail('subagents scrollbar disappeared after click')
console.log('  Code Assist section scrollbar track click PASS')
NODE

run_host drag 600 "$F_DIR/drag.txt" "$F_DIR/drag.ppm"
node - "$F_DIR/drag.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 289 drag ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const drag = lines.filter(l => l.startsWith('info scrollbar_drag ')).map(fields)
if (!drag.some(f => f.action === 'start' && f.axis === 'y' &&
    f.target === 'assist-section' && f.pane === 'subagents'))
  fail('scrollbar thumb drag did not start: ' + JSON.stringify(drag))
const moves = lines.filter(l => l.startsWith('info host_scrollbar ')).map(fields)
const moved = moves.find(f => f.action === 'drag' && f.source === 'pointer' &&
  f.target === 'assist-section' && f.pane === 'subagents')
if (!moved || moved.moved !== '1' || Number(moved.pos) <= 0)
  fail('scrollbar drag did not move section: ' + JSON.stringify(moves))
if (!drag.some(f => f.action === 'stop' && f.target === 'assist-section' &&
    f.pane === 'subagents' && f.pos === moved.pos))
  fail('scrollbar drag stop position mismatch: ' + JSON.stringify(drag))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const sub = secs.filter(s => s.key === 'subagents').pop()
if (!sub || sub.scroll !== moved.pos)
  fail('drag scroll not reflected in section state: ' + JSON.stringify(sub))
if (lines.some(l => /^info resize edges=/.test(l)))
  fail('scrollbar drag leaked into window resize')
console.log('  Code Assist section scrollbar drag PASS')
NODE

cat >"$F_DIR/tall.txt" <<'EOF'
assist on
focus ses_main
assist sections
EOF
run_host tall 1200 "$F_DIR/tall.txt" "$F_DIR/tall.ppm"
node - "$F_DIR/tall.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 289 tall ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const sub = secs.find(s => s.key === 'subagents')
const ssubs = secs.find(s => s.key === 'subsessions')
if (!sub || sub.rows !== '40' || sub.window !== '40' || sub.shown !== '40' ||
    sub.scrollbar !== '0' || sub.action_rows !== '40')
  fail('tall pane did not show all 40 subagents: ' + JSON.stringify(sub))
if (!ssubs || ssubs.rows !== '8' || ssubs.window !== '8' ||
    ssubs.shown !== '8' || ssubs.scrollbar !== '0')
  fail('tall pane subsessions should all show without bar: ' + JSON.stringify(ssubs))
console.log('  Code Assist tall pane all rows (past 32 cap) PASS')
NODE

cat >"$F_DIR/short.txt" <<'EOF'
assist on
focus ses_main
assist sections
assist geometry
EOF
run_host short 400 "$F_DIR/short.txt" "$F_DIR/short.ppm"
node - "$F_DIR/short.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 289 short ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const sub = secs.find(s => s.key === 'subagents')
const ssubs = secs.find(s => s.key === 'subsessions')
if (!sub || sub.window !== '6' || sub.shown !== '6' || sub.scrollbar !== '1')
  fail('short pane should keep 6-row floor and bar: ' + JSON.stringify(sub))
if (!ssubs || ssubs.window !== '6' || ssubs.shown !== '6' ||
    ssubs.scrollbar !== '1')
  fail('short pane subsessions should keep floor and bar: ' + JSON.stringify(ssubs))
const g = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).map(fields).pop()
if (!g || Number(g.scroll_max) <= 0)
  fail('short pane should overflow into whole-sidebar scroll: ' + JSON.stringify(g))
console.log('  Code Assist short pane 6-row floor/section bars PASS')
NODE

cat >"$F_DIR/tiny.txt" <<'EOF'
assist on
focus ses_main
assist sections
assist geometry
EOF
run_host tiny 280 "$F_DIR/tiny.txt" "$F_DIR/tiny.ppm"
node - "$F_DIR/tiny.out" "$F_DIR/tiny-click.txt" <<'NODE'
const fs = require('fs')
const [outPath, scriptPath] = process.argv.slice(2)
const lines = fs.readFileSync(outPath, 'utf8').split('\n')
function fail(m) { console.error('test: 289 tiny ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const g = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).map(fields).pop()
if (!g || Number(g.scroll_max) <= 0)
  fail('tiny pane should overflow into whole-sidebar scroll: ' + JSON.stringify(g))
const y = Number(g.bottom_y) - 10
fs.writeFileSync(scriptPath, [
  'focus ses_main',
  'assist on',
  `click-at 797 ${y}`,
  'assist geometry',
].join('\n') + '\n')
console.log('  Code Assist tiny pane whole-sidebar overflow state PASS')
NODE
run_host shortclick 280 "$F_DIR/tiny-click.txt" "$F_DIR/shortclick.ppm"
node - "$F_DIR/shortclick.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 289 global ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const sb = lines.filter(l => l.startsWith('info host_scrollbar ')).map(fields)
if (!sb.some(f => f.source === 'pointer' && f.target === 'assist' &&
    f.moved === '1' && Number(f.pos) > 0))
  fail('whole-Assist scrollbar click did not scroll: ' + JSON.stringify(sb))
const g = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).map(fields).pop()
if (!g || Number(g.scroll_top) <= 0)
  fail('whole-Assist scroll_top stayed 0: ' + JSON.stringify(g))
console.log('  Code Assist whole-sidebar scrollbar click PASS')
NODE
