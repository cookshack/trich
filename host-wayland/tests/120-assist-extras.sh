#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 120. Assist sidebar mode extras and clickable navigation (todo 027):
#   Dir counts + Code Sessions (titles/status/current, click switches code
#   session, None/empty state), Code Session title/Main/Subagents/Subsessions
#   extras (always-drawn headings, statuses/current marker, click switches
#   main/Code Sessions/subagent/subsession, current/stale no-op, section scroll
#   preserved),
#   Man Sections list from host Man result (current marker, click jumps section,
#   key n/p state preserved, hidden with no sections), editable Pages (N)
#   form-feed/CRLF pages, current page marker, click moves point/reveal,
#   no pages without formfeed or in diff/patch, dir line extra, partial/full
#   PPM parity, light/dark/scale, pointer click cursor/action, safe bounded
#   logs and token/secret non-leak.

E_DIR="$TMP/extras"
E_RUNTIME="$E_DIR/runtime"
E_WORK="$E_DIR/work"
E_BIN="$E_DIR/bin"
E_SOCK="$E_RUNTIME/context.sock"
E_TOKEN="$E_RUNTIME/token"
E_FIXTURE="$SCRIPT_DIR/assist-extras.events.jsonl"
E_SECRET="ASSIST_EXTRAS_SECRET_7c3d1e"
E_EMPTY_RUNTIME="$E_DIR/runtime-empty"
E_EMPTY_WORK="$E_DIR/work-empty"
E_EMPTY_FIXTURE="$E_DIR/empty.events.jsonl"

mkdir -p "$E_RUNTIME" "$E_WORK/sub" "$E_WORK/empty" "$E_BIN" \
  "$E_DIR/steps"
chmod 700 "$E_RUNTIME"
printf 'notes line\n' >"$E_WORK/notes.txt"
printf 'package sub\n\nfunc deep() {}\n' >"$E_WORK/sub/util.go"
cat >"$E_WORK/pages.txt" <<EOF
Cover title

Second page alpha $E_SECRET
EOF
python3 - "$E_WORK/pages.txt" <<'PY'
import sys
lines = ["Cover title\r\n", "\f\r\n", "Second page alpha ASSIST_EXTRAS_SECRET_7c3d1e\r\n"]
for i in range(3, 40):
    lines.append("filler line %02d\r\n" % i)
lines.append("\f\r\n")
lines.append("Third page omega\r\n")
for i in range(43, 56):
    lines.append("tail line %02d\r\n" % i)
open(sys.argv[1], "wb").write("".join(lines).encode())
PY
cat >"$E_WORK/fix.patch" <<'EOF'
--- a/notes.txt
+++ b/notes.txt

+patched line
EOF
: >"$E_EMPTY_FIXTURE"
cat >"$E_BIN/man" <<'SH'
#!/bin/sh
isw=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  last="$a"
done
case "$last" in
  body)
    if [ "$isw" = 1 ]; then printf '/fake/man1/body.1.gz\n'; exit 0; fi
    printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - sidebar man test page\n\nSYNOPSIS\n       body [OPTIONS]\n\nSECTION A\n       first section\n\nSECTION B\n       second section\n'
    exit 0
    ;;
  printf)
    if [ "$isw" = 1 ]; then printf '/fake/man3/printf.3.gz\n'; exit 0; fi
    printf 'PRINTF(3)                          Library Functions                      PRINTF(3)\n\nNAME\n       printf - format PRINTF_TARGET_MARKER\n\nSEE ALSO\n       body(1)\n'
    exit 0
    ;;
  nosections)
    if [ "$isw" = 1 ]; then printf '/fake/man1/nosections.1.gz\n'; exit 0; fi
    printf 'NOSEC(1)                           User Commands                         NOSEC(1)\n       plain body without section headings\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
SH
chmod +x "$E_BIN/man"

PATH="$E_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$E_RUNTIME" --work "$E_WORK" \
  --context-id ctx-host-assist-extras --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$E_FIXTURE" \
  >"$E_DIR/svc.out" 2>"$E_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$E_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 120 service exited early" >&2
    cat "$E_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$E_SOCK" ] || {
  echo "test: 120 context socket did not appear" >&2
  cat "$E_DIR/svc.err" >&2 || true
  exit 1
}
E_TOKEN_VALUE=$(cat "$E_TOKEN")

run_e_host() {
  name=$1
  script=$2
  shift 2
  set +e
  TRICH_SECRET_TOKEN="$E_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$E_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$E_SOCK" --token-file "$E_TOKEN" --role edit \
    --work "$E_WORK" --exit-after-ready --script "$script" \
    --ppm "$E_DIR/$name.ppm" --width 800 --height 400 "$@" \
    >"$E_DIR/$name.out" 2>"$E_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 120 host $name exited $rc" >&2
    cat "$E_DIR/$name.out" "$E_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$E_DIR/$name.err" || {
    echo "test: 120 host $name missing ready stage" >&2
    cat "$E_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$E_DIR/$name.out"; then
    echo "test: 120 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$E_DIR/$name.out" >&2 || true
    exit 1
  fi
}

fail() {
  echo "test: 120 $*" >&2
  exit 1
}

# ---- 1. Dir counts / refresh / Code Sessions section ----------------------
cat >"$E_DIR/dir-probe.txt" <<'EOF'
assist on
open-dir .
assist geometry
assist status
assist sections
dir sort size
assist status
dir filter notes
assist status
dir filter
dir mark notes.txt
assist status
EOF
run_e_host dir-probe "$E_DIR/dir-probe.txt" --ppm-step-dir "$E_DIR/steps-dir"
node - "$E_DIR/dir-probe.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 dir-probe ' + m); process.exit(1) }
const assists = lines.filter(l => l.startsWith('info host_assist ') && / surface=dir /.test(l))
if (assists.length < 4) fail('missing Dir host_assist logs: ' + assists.length)
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const first = fields(assists[0])
if (first.text !== 'Assist Dir: Directory, Listing, Marks, Code Sessions') fail('Dir text: ' + first.text)
if (first.sections !== '4') fail('Dir sections: ' + first.sections)
if (first.dir_counts !== '1' || first.dir_files !== '3' || first.dir_dirs !== '2' || first.dir_links !== '0')
  fail('initial counts: ' + JSON.stringify(first))
const filtered = assists.find(l => fields(l).dir_files === '1')
if (!filtered || fields(filtered).dir_dirs !== '0')
  fail('filtered counts missing: ' + JSON.stringify(assists.map(fields).map(f => [f.dir_files, f.dir_dirs])))
const marked = fields(assists[assists.length - 1])
if (marked.dir_files !== '3' || marked.dir_dirs !== '2' || marked.hash === fields(assists[2]).hash)
  fail('marks/refresh hash or counts stale: ' + JSON.stringify(marked))
const sections = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const counts = sections.find(s => s.key === 'dir-counts')
if (!counts || counts.rows !== '1' || counts.action_rows !== '0')
  fail('dir-counts section missing: ' + JSON.stringify(sections))
const cs = sections.find(s => s.key === 'code-sessions')
if (!cs || cs.heading !== 'Code Sessions' || cs.rows !== '3' || cs.action_rows !== '3' || cs.current !== '-1')
  fail('Code Sessions section missing: ' + JSON.stringify(sections))
if (!lines.some(l => /^info service_session .* id=ses_main .* title="Fix parser"/.test(l)))
  fail('service session title missing')
// Geometry for the pointer click on the Code Sessions row.
const geom = fields(assists.find(l => / surface=dir /.test(l) && / visible=1 /.test(l)) || assists[0])
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const m = vp.match(/ line_h=(\d+) /)
if (!m) fail('viewport line_h missing: ' + vp)
const lineH = Number(m[1])
const scale = Number(geom.scale)
const y0 = Number(geom.y0)
const x0 = Number(geom.x0)
const x1 = Number(geom.x1)
const line = Number(cs.first_row_line)
if (!(line >= 0 && lineH > 0 && x1 > x0 && scale > 0)) fail('bad click geometry')
const geomRows = lines.filter(l => l.startsWith('info host_assist_geometry '))
  .map(fields)
const rowGeom = geomRows.find(f => Number(f.line) === line)
if (!rowGeom) fail('missing layout geometry for action row ' + line)
const scrollMax = Number(geom.scroll_max)
const scrollGeom = geomRows.find(f => Number(f.line) === scrollMax) || rowGeom
const cx = ((x0 + x1) / 2) / scale
const cy = (y0 + Number(rowGeom.y) - Number(scrollGeom.y) +
            Number(rowGeom.h) / 2) / scale
const f = n => n.toFixed(3)
fs.writeFileSync(Path.join(dir, 'dir-pointer.txt'), [
  'assist on',
  'assist scroll bottom',
  'assist sections',
  'cursor-probe ' + f(cx) + ' ' + f(cy),
  'click-at ' + f(cx) + ' ' + f(cy),
  'assist sections',
].join('\n') + '\n')
const firstPpm = Path.join(dir, 'steps-dir', 'step-02.ppm')
if (!fs.existsSync(firstPpm)) fail('missing dir PPM')
console.log('  Dir counts/filter/marks/sections + pointer geometry PASS')
NODE
check_ppm_ink "$E_DIR/dir-probe.ppm" 800 400 50
for st in 02 04 06 08 10 12; do
  [ -f "$E_DIR/steps-dir/step-$st.ppm" ] && \
    check_ppm_ink "$E_DIR/steps-dir/step-$st.ppm" 800 400 50
done

# ---- 2. Pointer click on Dir Code Sessions row ----------------------------
run_e_host dir-pointer "$E_DIR/dir-pointer.txt" \
  --ppm-step-dir "$E_DIR/steps-pointer"
node - "$E_DIR/dir-pointer.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const [ out ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 dir-pointer ' + m); process.exit(1) }
if (!lines.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('pointer cursor over action row missing')
if (!lines.some(l => /^info host_assist action=click in_sidebar=1 consumed=1 source=pointer /.test(l)))
  fail('sidebar pointer click not consumed')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=session section=code-sessions row=0 .* target="ses_main" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('Code Sessions pointer action log missing: ' + JSON.stringify(lines.filter(l => l.startsWith('info host_assist_action'))))
if (!lines.some(l => /^info window_request .* op=focus .*fields="session":"ses_main"$/.test(l)))
  fail('Code Sessions click did not send focus session request')
if (!lines.some(l => /^info service_layout .* focus=view-[0-9]+ .* active_kind=external-stream/.test(l)))
  fail('Code Sessions click did not switch to Code view')
if (lines.some(l => /^info window_event .*set-point/.test(l)))
  fail('sidebar click leaked into editor set-point')
const sections = lines.filter(l => l.startsWith('info host_assist_section '))
const lastMain = sections.filter(l => / key=main .* current=0 /.test(l)).pop()
if (!lastMain) fail('Code view Main current marker missing after switch')
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code .* text="Assist Code: Session, Code Sessions, Subagents, Subsessions, Pending"/.test(l)))
  fail('Code extras summary missing after pointer switch')
console.log('  pointer Code Sessions click/focus/current assertions PASS')
NODE
check_ppm_ink "$E_DIR/dir-pointer.ppm" 800 400 50
if cmp -s "$E_DIR/steps-pointer/step-04.ppm" "$E_DIR/steps-pointer/step-05.ppm"; then
  fail "pointer click PPM did not change"
fi

# ---- 3. Code extras probe, switching, scroll preserve, stale/current ------
cat >"$E_DIR/code-probe.txt" <<'EOF'
assist on
focus ses_main
assist sections
EOF
run_e_host code-probe "$E_DIR/code-probe.txt"
node - "$E_DIR/code-probe.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 code-probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const get = k => secs.find(s => s.key === k)
for (const [ key, heading, rows, shown, current ] of [
  [ 'session-title', '', '1', '1', '-1' ],
  [ 'main', '', '1', '1', '0' ],
  [ 'code-sessions', 'Code Sessions', '3', '3', '0' ],
  [ 'subagents', 'Subagents', '7', '6', '-1' ],
  [ 'subsessions', 'Subsessions', '2', '2', '-1' ],
]) {
  const s = get(key)
  if (!s || s.heading !== heading || s.rows !== rows || s.shown !== shown ||
      s.current !== current)
    fail(key + ' section mismatch: ' + JSON.stringify(s))
}
if (get('subagents').action_rows !== '6' || get('subsessions').action_rows !== '2')
  fail('lane action rows mismatch: ' + JSON.stringify(secs))
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code .* sections=5 .* text="Assist Code: Session, Code Sessions, Subagents, Subsessions, Pending"/.test(l)))
  fail('Code extras text missing')
const f = n => Number(n)
const mainLine = f(get('main').first_row_line)
const subFirst = f(get('subagents').first_row_line)
const subsFirst = f(get('subsessions').first_row_line)
if (!(mainLine >= 0 && subFirst > mainLine && subsFirst > subFirst))
  fail('bad section line indices')
fs.writeFileSync(Path.join(dir, 'code-action.txt'), [
  'assist on',
  'focus ses_main',
  'assist sections',
  'assist scroll-section subagents down 1',
  'assist sections',
  'assist status',
  'assist sections',
  'assist row subagents 1',
  'assist sections',
  'assist row main 0',
  'assist sections',
  'open-dir .',
  'assist sections',
  'focus ses_main',
  'assist sections',
  'assist row subsessions 0',
  'assist sections',
  'assist row main 0',
  'assist sections',
  'assist row code-sessions 0',
  'assist row code-sessions 1',
  'assist sections',
  'assist row main 0',
  'assist sections',
].join('\n') + '\n')
console.log('  Code extras probe PASS')
NODE
run_e_host code-action "$E_DIR/code-action.txt" \
  --ppm-step-dir "$E_DIR/steps-code"
node - "$E_DIR/code-action.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 code-action ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const scrollLogs = lines.filter(l => l.startsWith('info host_assist_section_scroll ')).map(fields)
if (!scrollLogs.some(s => s.key === 'subagents' && s.scroll === '1' && s.moved === '1'))
  fail('section scroll down missing: ' + JSON.stringify(scrollLogs))
const subSections = secs.filter(s => s.key === 'subagents')
// scroll preserved on refresh/status and across Dir focus round-trip
if (!subSections.some(s => s.scroll === '1' && s.current === '-1'))
  fail('scroll 1 not logged: ' + JSON.stringify(subSections))
const afterSubSwitch = secs.filter(s => s.key === 'subagents' && s.current === '1').pop()
if (!afterSubSwitch || afterSubSwitch.scroll !== '1')
  fail('subagent current/scroll marker missing: ' + JSON.stringify(subSections))
if (!lines.some(l => /^info host_assist_action .* kind=session section=subagents row=1 .* target="ses_call_2" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('subagent row click log missing')
if (!lines.some(l => /^info service_layout .* focus=view-[0-9]+ .* active_title="Task: task 2 scan tests/.test(l)))
  fail('subagent row click did not switch view')
if (!lines.some(l => /^info host_assist_action .* kind=session section=main row=0 .* target="ses_main" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('Main row switch log missing')
if (!lines.some(l => /^info service_layout .* focus=view-[0-9]+ .* active_title="Code: Fix parser"/.test(l)))
  fail('Main row switch did not focus main view')
if (!lines.some(l => /^info host_assist_action .* kind=session section=subsessions row=0 .* target="ses_adopt_1" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('subsession row click log missing')
if (!lines.some(l => /^info service_layout .* focus=view-[0-9]+ .* active_kind=external-stream/.test(l)))
  fail('subsession row click did not switch view')
if (!secs.some(s => s.key === 'subsessions' && s.current === '0'))
  fail('subsession current marker missing after switch')
if (!lines.some(l => /^info host_assist_action .* section=code-sessions row=0 .* target="ses_main" result=current ok=1 no_mutation=1$/.test(l)))
  fail('Code Sessions current row no-op missing')
if (!lines.some(l => /^info host_assist_action .* section=code-sessions row=1 .* target="ses_adopt_1" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('Code Sessions row switch log missing')
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code .* text="Assist Code: Session, Code Sessions, Subagents, Subsessions, Pending"/.test(l)))
  fail('Code Sessions row switch did not rebuild Code extras')
if (!secs.some(s => s.key === 'code-sessions' && s.rows === '3' && s.action_rows === '3'))
  fail('Code/Dir Code Sessions section missing in round-trip')
if (!subSections.some(s => s.scroll === '1' && s.current === '-1'))
  fail('subagents scroll offset lost across rebuild')
console.log('  Code main/subagent/subsession switch + scroll preserve assertions PASS')
NODE
check_ppm_ink "$E_DIR/code-action.ppm" 800 400 50

# Empty Code headings (always drawn) + current/stale no-op click.
cat >"$E_DIR/code-empty.txt" <<'EOF'
assist on
code-new Empty Session
assist sections
assist status
EOF
run_e_host code-empty "$E_DIR/code-empty.txt"
node - "$E_DIR/code-empty.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 code-empty ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
for (const [ key, heading, rows, actionRows ] of [
  [ 'subagents', 'Subagents', '0', '0' ],
  [ 'subsessions', 'Subsessions', '0', '0' ],
  [ 'main', '', '1', '1' ],
]) {
  const s = secs.find(x => x.key === key)
  if (!s || s.heading !== heading || s.rows !== rows || s.action_rows !== actionRows)
    fail(key + ' empty-heading mismatch: ' + JSON.stringify(s))
}
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code .* text="Assist Code: Session, Code Sessions, Subagents, Subsessions, Pending"/.test(l)))
  fail('empty Code extras text/headings missing')
if (secs.find(x => x.key === 'main').current !== '0')
  fail('new Code session main current marker missing')
const mainLine = Number(secs.find(x => x.key === 'main').first_row_line)
fs.writeFileSync(Path.join(dir, 'code-current.txt'), [
  'assist on',
  'assist row main 0',
  'assist row subagents 0',
  'assist click 95',
].join('\n') + '\n')
console.log('  Code empty headings PASS')
NODE
run_e_host code-current "$E_DIR/code-current.txt"
node - "$E_DIR/code-current.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 code-current ' + m); process.exit(1) }
if (!lines.some(l => /^info host_assist_action .* section=main .* result=current ok=1 no_mutation=1$/.test(l)))
  fail('clicking current lane row not a no-op')
if (!lines.some(l => /^info host_assist_action .* result=stale ok=0 no_mutation=1$/.test(l)))
  fail('stale/out-of-range row click not a safe no-op')
if (lines.some(l => /^info window_request .* op=focus /.test(l)))
  fail('current/stale click sent a focus request')
console.log('  current/stale row safe no-op assertions PASS')
NODE

# No per-frame request/process storm: repeated status/sections/scroll-section
# commands only issue the explicit focus request; refresh never sends new ops.
cat >"$E_DIR/refresh-storm.txt" <<'EOF'
assist on
focus ses_main
assist status
assist status
assist status
assist scroll-section subagents down 1
assist status
assist sections
assist sections
assist status
EOF
run_e_host refresh-storm "$E_DIR/refresh-storm.txt"
node - "$E_DIR/refresh-storm.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 refresh-storm ' + m); process.exit(1) }
const reqs = lines.filter(l => l.startsWith('info window_request '))
if (reqs.length !== 1)
  fail('refresh generated extra window requests: ' + JSON.stringify(reqs))
if (!/^info window_request .* op=focus .*fields="view":"view-[0-9]+"$/.test(reqs[0]))
  fail('unexpected request: ' + reqs[0])
const assists = lines.filter(l => l.startsWith('info host_assist ') && / source=state /.test(l))
if (assists.length > 80)
  fail('per-frame sidebar log storm: ' + assists.length)
if (lines.some(l => /subprocess|spawn|git |exec /i.test(l) && l.startsWith('info host_assist')))
  fail('subprocess activity logged during sidebar refresh')
console.log('  no per-frame request/process storm assertions PASS')
NODE

# ---- 4. Editable Pages / dir line / CRLF / diff excluded ------------------
cat >"$E_DIR/pages-probe.txt" <<'EOF'
assist on
open-file pages.txt 1 1
assist sections
assist status
EOF
run_e_host pages-probe "$E_DIR/pages-probe.txt"
node - "$E_DIR/pages-probe.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 pages-probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const pages = secs.find(s => s.key === 'pages')
const dirSec = secs.find(s => s.key === 'dir')
if (!pages || pages.heading !== 'Pages (2)' || pages.rows !== '2' ||
    pages.shown !== '2' || pages.current !== '-1' || pages.action_rows !== '2')
  fail('pages section mismatch: ' + JSON.stringify(secs))
if (!dirSec || dirSec.rows !== '1' || dirSec.action_rows !== '0')
  fail('editable dir line section missing: ' + JSON.stringify(secs))
if (!lines.some(l => /^info host_assist .* surface=document .* mode=text .* sections=2 .* text="Assist Text: File, Pages \(2\)"/.test(l)))
  fail('Pages text missing')
if (!lines.some(l => /^info host_assist .* surface=document .* mode=text .* actions=2 /.test(l)))
  fail('Pages + Dir link actions count missing')
fs.writeFileSync(Path.join(dir, 'pages-action.txt'), [
  'assist on',
  'open-file pages.txt 1 1',
  'assist sections',
  'assist row pages 0',
  'assist sections',
  'assist row pages 1',
  'assist sections',
].join('\n') + '\n')
console.log('  Pages probe/dir line PASS')
NODE
run_e_host pages-action "$E_DIR/pages-action.txt" \
  --ppm-step-dir "$E_DIR/steps-pages"
node - "$E_DIR/pages-action.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 pages-action ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
if (!lines.some(l => /^info host_assist_action .* kind=page section=pages row=0 index=2 line=3 .* result=jumped ok=1 no_mutation=0$/.test(l)))
  fail('page 0 click log missing')
if (!lines.some(l => /^info host_assist_action .* kind=page section=pages row=1 index=41 line=42 .* result=jumped ok=1 no_mutation=0$/.test(l)))
  fail('page 1 click log missing')
if (!lines.some(l => / point_line=2 point_col=0 /.test(l)))
  fail('page 0 click did not move point to line 3')
if (!lines.some(l => / point_line=41 point_col=0 /.test(l)))
  fail('page 1 click did not move point to line 42 (CRLF)')
const pageSecs = lines.filter(l => l.startsWith('info host_assist_section ') && / key=pages /.test(l)).map(fields)
if (!pageSecs.some(s => s.current === '0') || !pageSecs.some(s => s.current === '1'))
  fail('page current marker not updated: ' + JSON.stringify(pageSecs))
if (!lines.some(l => /^info window_request .* op=view-scroll .*fields="y":\d+/.test(l)))
  fail('page 1 click did not scroll/reveal line')
if (!lines.some(l => /^info service_layout .* scroll_y=[1-9]\d* /.test(l)))
  fail('page 1 scroll did not move pane')
console.log('  Pages click/point/scroll/current assertions PASS')
NODE
check_ppm_ink "$E_DIR/pages-action.ppm" 800 400 50

cat >"$E_DIR/no-pages.txt" <<'EOF'
assist on
open-file notes.txt 1 1
assist sections
assist status
open-file fix.patch 1 1
assist sections
assist status
open-file sub/util.go 1 1
assist sections
assist status
EOF
run_e_host no-pages "$E_DIR/no-pages.txt"
node - "$E_DIR/no-pages.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 no-pages ' + m); process.exit(1) }
if (lines.some(l => l.startsWith('info host_assist_section ') && / key=pages /.test(l)))
  fail('Pages section appeared without formfeed/diff file')
const dirs = lines.filter(l => l.startsWith('info host_assist_section ') && / key=dir /.test(l))
if (dirs.length < 3)
  fail('editable dir line section missing for plain/diff/nested files')
const textLogs = lines.filter(l => l.startsWith('info host_assist ') && / surface=document /.test(l))
if (!textLogs.some(l => / mode=text .* text="Assist Text: File"/.test(l)))
  fail('plain editable summary missing')
if (!textLogs.some(l => / mode=diff .* text="Assist Diff: File"/.test(l)))
  fail('diff file not detected as diff mode')
console.log('  no-formfeed/diff pages exclusion + dir line assertions PASS')
NODE

# ---- 5. Man Sections extras (click/jump, key state, no-sections hidden) ----
cat >"$E_DIR/man-probe.txt" <<'EOF'
assist on
man open body 1
man wait 5000
assist sections
man status
EOF
run_e_host man-probe "$E_DIR/man-probe.txt"
node - "$E_DIR/man-probe.out" "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 120 man-probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const ms = secs.find(s => s.key === 'man-sections')
if (!ms || ms.heading !== 'Sections' || ms.rows !== '4' || ms.shown !== '4' ||
    ms.current !== '0' || ms.action_rows !== '4')
  fail('man-sections section mismatch: ' + JSON.stringify(secs))
if (!lines.some(l => /^info host_assist .* surface=man .* mode=man .* sections=2 .* text="Assist Man: Page, Sections"/.test(l)))
  fail('Man Sections text missing')
const first = Number(ms.first_row_line)
fs.writeFileSync(Path.join(dir, 'man-action.txt'), [
  'assist on',
  'man open body 1',
  'man wait 5000',
  'assist sections',
  'assist row man-sections 2',
  'assist sections',
  'key n',
  'assist sections',
  'key p',
  'assist sections',
  'man open printf 1',
  'man wait 5000',
  'assist sections',
].join('\n') + '\n')
console.log('  Man sections probe PASS')
NODE
run_e_host man-action "$E_DIR/man-action.txt" \
  --ppm-step-dir "$E_DIR/steps-man"
node - "$E_DIR/man-action.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 man-action ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
if (!lines.some(l => /^info host_assist_action .* kind=man-section section=man-sections row=2 index=2 .* result=selected ok=1 no_mutation=0$/.test(l)))
  fail('man section click action log missing')
if (!lines.some(l => /^info man_section action=select index=2 count=4 .* source=assist$/.test(l)))
  fail('man section click did not use host man section-select path')
if (!lines.some(l => /^info man_section action=next index=3 count=4 .* source=key$/.test(l)))
  fail('man key n section move missing')
if (!lines.some(l => /^info man_section action=prev index=2 count=4 .* source=key$/.test(l)))
  fail('man key p section move missing')
const ms = lines.filter(l => l.startsWith('info host_assist_section ') && / key=man-sections /.test(l)).map(fields)
if (!ms.some(s => s.current === '2') || !ms.some(s => s.current === '3'))
  fail('man current section marker not updated: ' + JSON.stringify(ms))
if (!ms.some(s => s.rows === '2' && s.current === '0'))
  fail('man sections not refreshed for new page: ' + JSON.stringify(ms))
if (!lines.some(l => /^info host_assist .* surface=man .* text="Assist Man: Page, Sections"/.test(l)))
  fail('man page summary missing')
console.log('  Man section click/keys/refresh assertions PASS')
NODE

cat >"$E_DIR/man-nosections.txt" <<'EOF'
assist on
man open nosections 1
man wait 5000
assist sections
assist status
EOF
run_e_host man-nosections "$E_DIR/man-nosections.txt"
node - "$E_DIR/man-nosections.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 man-nosections ' + m); process.exit(1) }
if (lines.some(l => l.startsWith('info host_assist_section ') && / key=man-sections /.test(l)))
  fail('Man Sections shown for page with no sections')
if (!lines.some(l => /^info host_assist .* surface=man .* text="Assist Man: Page"/.test(l)))
  fail('Man no-sections summary wrong')
console.log('  Man hidden Sections on no-section page PASS')
NODE

# ---- 6. Empty Dir counts + Code Sessions None state -----------------------
cat >"$E_DIR/dir-empty.txt" <<EOF
assist on
open-dir $E_WORK/empty
assist status
assist sections
EOF
run_e_host dir-empty "$E_DIR/dir-empty.txt"
node - "$E_DIR/dir-empty.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 dir-empty ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const a = lines.filter(l => l.startsWith('info host_assist ') && / surface=dir /.test(l)).pop()
if (!a) fail('missing Dir log')
const f = fields(a)
if (f.dir_counts !== '1' || f.dir_files !== '0' || f.dir_dirs !== '0')
  fail('empty dir counts not zero: ' + JSON.stringify(f))
const cs = lines.filter(l => l.startsWith('info host_assist_section ') && / key=code-sessions /.test(l)).map(fields).pop()
if (!cs || Number(cs.rows) < 1 || Number(cs.action_rows) !== Number(cs.rows))
  fail('Dir Code Sessions rows/actions mismatch: ' + JSON.stringify(cs))
console.log('  empty Dir counts PASS')
NODE

mkdir -p "$E_EMPTY_RUNTIME" "$E_EMPTY_WORK"
chmod 700 "$E_EMPTY_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$E_EMPTY_RUNTIME" \
  --work "$E_EMPTY_WORK" --context-id ctx-host-assist-empty --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$E_EMPTY_FIXTURE" \
  >"$E_DIR/svc-empty.out" 2>"$E_DIR/svc-empty.err" &
E_EMPTY_PID=$!
i=0
while [ ! -S "$E_EMPTY_RUNTIME/context.sock" ] && [ "$i" -lt 500 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$E_EMPTY_RUNTIME/context.sock" ] || fail "empty service socket missing"
cat >"$E_DIR/none.txt" <<'EOF'
assist on
open-dir .
assist sections
assist status
EOF
set +e
PATH="$E_BIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$E_EMPTY_RUNTIME/context.sock" \
  --token-file "$E_EMPTY_RUNTIME/token" --role edit --work "$E_EMPTY_WORK" \
  --exit-after-ready --script "$E_DIR/none.txt" --ppm "$E_DIR/none.ppm" \
  --width 800 --height 400 >"$E_DIR/none.out" 2>"$E_DIR/none.err"
rc=$?
set -e
kill -TERM "$E_EMPTY_PID" 2>/dev/null || true
wait "$E_EMPTY_PID" 2>/dev/null || true
[ "$rc" -eq 0 ] || {
  cat "$E_DIR/none.out" "$E_DIR/none.err" >&2 || true
  fail "empty-fixture host exited $rc"
}
node - "$E_DIR/none.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 120 none ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const cs = lines.filter(l => l.startsWith('info host_assist_section ') && / key=code-sessions /.test(l)).map(fields).pop()
if (!cs || cs.rows !== '1' || cs.action_rows !== '0')
  fail('Code Sessions None empty state missing: ' + JSON.stringify(cs))
if (!lines.some(l => /^info host_assist .* surface=dir .* dir_counts=1 dir_files=0 dir_dirs=0 dir_links=0/.test(l)))
  fail('empty workspace Dir counts missing')
console.log('  Code Sessions None empty state PASS')
NODE
check_ppm_ink "$E_DIR/none.ppm" 800 400 50

# ---- 7. Light/dark/scale + partial/full redraw parity with extras ---------
cat >"$E_DIR/theme.txt" <<SCRIPT
open-file $E_WORK/pages.txt 1 1
assist on
assist status
theme light
assist status
key C-=
assist status
theme dark
assist status
key C--
assist status
SCRIPT
run_e_host theme "$E_DIR/theme.txt" --ppm-step-dir "$E_DIR/steps-theme"
for st in 02 04 06 08; do
  check_ppm_ink "$E_DIR/steps-theme/step-$st.ppm" 800 400 50
done
cmp -s "$E_DIR/steps-theme/step-02.ppm" "$E_DIR/steps-theme/step-04.ppm" &&
  fail "light theme PPM unchanged with extras"
cmp -s "$E_DIR/steps-theme/step-04.ppm" "$E_DIR/steps-theme/step-06.ppm" &&
  fail "zoom/scale PPM unchanged with extras"
grep -q '^info host_assist .* visible=1 enabled=1 .* theme=light ' "$E_DIR/theme.out" ||
  fail "light theme sidebar log missing"
grep -q '^info host_assist .* visible=1 enabled=1 .* theme=dark ' "$E_DIR/theme.out" ||
  fail "dark theme sidebar log missing"

cat >"$E_DIR/dirty.txt" <<'SCRIPT'
focus ses_main
assist on
assist status
assist scroll-section subagents down 1
assist sections
theme light
theme dark
assist off
SCRIPT
run_parity() {
  pname=$1
  shift
  set +e
  TRICH_SECRET_TOKEN="$E_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$E_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$E_SOCK" --token-file "$E_TOKEN" --role edit --work "$E_WORK" \
    --exit-after-ready --script "$E_DIR/dirty.txt" \
    --ppm-step-dir "$E_DIR/steps-par-$pname" --ppm "$E_DIR/par-$pname.ppm" \
    --width 800 --height 180 --no-syntax "$@" \
    >"$E_DIR/par-$pname.out" 2>"$E_DIR/par-$pname.err"
  prc=$?
  set -e
  [ "$prc" -eq 0 ] || {
    cat "$E_DIR/par-$pname.out" "$E_DIR/par-$pname.err" >&2 || true
    fail "parity host $pname exited $prc"
  }
}
run_parity partial
run_parity full --full-redraw
for ppm in "$E_DIR"/steps-par-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  cmp -s "$ppm" "$E_DIR/steps-par-full/$base" ||
    fail "extras partial/full redraw PPM differs: $base"
done
echo "test: PASS extras partial/full redraw PPM parity"

# ---- 8. Safe logs / secrets / token non-leak ------------------------------
for f in "$E_DIR"/*.out "$E_DIR"/*.err "$E_DIR"/svc*.out "$E_DIR"/svc*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$E_TOKEN_VALUE" "$f"; then
    fail "capability token leaked into $f"
  fi
  if grep -Eq '^info host_assist(_section|_action)? .*'"$E_SECRET" "$f"; then
    fail "page content secret leaked into assist logs in $f"
  fi
done
for f in "$E_DIR"/*.ppm "$E_DIR"/steps-*/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$E_TOKEN_VALUE" "$f"; then
    fail "capability token leaked into $f"
  fi
done
node - "$E_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
const fails = []
for (const name of fs.readdirSync(dir)) {
  if (!name.endsWith('.out')) continue
  const lines = fs.readFileSync(Path.join(dir, name), 'utf8').split('\n')
  for (const l of lines) {
    if (!l.startsWith('info host_assist ')) continue
    if (l.includes(' action=click ')) continue
    const m = l.match(/ text="([^"]*)"/)
    if (!m) { fails.push(name + ': missing text= ' + l); continue }
    if (m[1].length > 160) fails.push(name + ': text unbounded')
    if (!/^Assist/.test(m[1])) fails.push(name + ': text unsafe ' + m[1])
    if (l.length > 1200) fails.push(name + ': host_assist line unbounded')
  }
  for (const l of lines) {
    if (!l.startsWith('info host_assist_action ')) continue
    if (l.length > 400) fails.push(name + ': action log unbounded')
  }
  for (const l of lines) {
    if (/C-x v steer|y allow|q answer|C-x g next|C-x a show|Keys: n next|Up\/Down\/Page scroll|\(A-x options\)/.test(l))
      fails.push(name + ': removed visible key hint leaked: ' + l)
  }
}
if (fails.length) {
  console.error('test: 120 log safety: ' + fails.slice(0, 4).join('; '))
  process.exit(1)
}
console.log('  host_assist safe bounded logs/non-leak PASS')
NODE

echo "test: PASS Assist sidebar extras/clickable navigation/pages/man/code/dir"
echo "test: ALL PASS"
