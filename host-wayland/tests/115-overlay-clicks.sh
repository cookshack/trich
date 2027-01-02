#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 115. Prompt overlays/pickers and Man link pointer interactions:
#   search-results click selects/opens exact match with source=pointer; session
#   picker click switches; attention buffer click focuses; open-recent click
#   opens selected recent; open-file/open-dir suggestion click accepts through
#   validated completion/path-submit (dir descent, confinement/empty safe);
#   header/blank/outside clicks consume with no underlying requests; Man footer
#   and inline links open safely and unsafe URL links refuse, non-link/header/
#   footer clicks no-op; hand/default cursor probes; PPM changes and token
#   non-leak.
C115_DIR="$TMP/overlay"
C115_RUNTIME1="$C115_DIR/runtime1"
C115_RUNTIME2="$C115_DIR/runtime2"
C115_WORK1="$C115_DIR/work1"
C115_WORK2="$C115_DIR/work2"
C115_SOCK1="$C115_RUNTIME1/context.sock"
C115_SOCK2="$C115_RUNTIME2/context.sock"
C115_TOKEN1="$C115_RUNTIME1/token"
C115_TOKEN2="$C115_RUNTIME2/token"
C115_FAKEBIN="$C115_DIR/bin"
C115_STEPS="$C115_DIR/steps"
mkdir -p "$C115_RUNTIME1" "$C115_RUNTIME2" "$C115_WORK1/sub/nested" \
  "$C115_WORK2" "$C115_FAKEBIN" "$C115_STEPS"
chmod 700 "$C115_RUNTIME1" "$C115_RUNTIME2"
printf 'findtoken first\nxx findtoken second\nfindtoken third\n' \
  >"$C115_WORK1/searchtarget.txt"
printf 'alpha one\n' >"$C115_WORK1/alpha.txt"
printf 'package parser\n' >"$C115_WORK1/parser.go"
printf 'package sub\n' >"$C115_WORK1/sub/util.go"
printf 'deep\n' >"$C115_WORK1/sub/nested/deep.txt"
printf 'hidden\n' >"$C115_WORK1/.hidden.txt"
ln -s /etc "$C115_WORK1/escape"
printf 'package parser\n' >"$C115_WORK2/parser.go"

cat >"$C115_FAKEBIN/man" <<'SH'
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
    printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - marker BODY_MARKER_XYZ\n\nSEE ALSO\n       printf(3)\n'
    exit 0
    ;;
  printf)
    if [ "$isw" = 1 ]; then printf '/fake/man3/printf.3.gz\n'; exit 0; fi
    printf 'PRINTF(3)                          Library Functions                      PRINTF(3)\n\nNAME\n       printf - format PRINTF_TARGET_MARKER\n\nSEE ALSO\n       body(1)\n'
    exit 0
    ;;
  weblink)
    if [ "$isw" = 1 ]; then printf '/fake/man1/weblink.1.gz\n'; exit 0; fi
    printf 'WEBLINK(1)                          User Commands                        WEBLINK(1)\n\nNAME\n       weblink - marker WEBLINK_BODY\n\nSEE ALSO\n       https://example.com/path\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
SH
chmod +x "$C115_FAKEBIN/man"

PATH="$C115_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$C115_RUNTIME1" --work "$C115_WORK1" --context-id ctx-host-overlay1 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$C115_DIR/svc1.out" 2>"$C115_DIR/svc1.err" &
SVC1_PID=$!
i=0
while [ ! -S "$C115_SOCK1" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC1_PID" 2>/dev/null; then
    echo "test: overlay service1 exited early" >&2
    cat "$C115_DIR/svc1.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C115_SOCK1" ] || {
  echo "test: overlay service1 socket did not appear" >&2
  cat "$C115_DIR/svc1.err" >&2 || true
  exit 1
}
C115_TOKEN1_VALUE=$(cat "$C115_TOKEN1")

PATH="$C115_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$C115_RUNTIME2" --work "$C115_WORK2" \
  --context-id ctx-host-overlay2 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m6-row.events.jsonl" \
  >"$C115_DIR/svc2.out" 2>"$C115_DIR/svc2.err" &
SVC2_PID=$!
i=0
while [ ! -S "$C115_SOCK2" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC2_PID" 2>/dev/null; then
    echo "test: overlay service2 exited early" >&2
    cat "$C115_DIR/svc2.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C115_SOCK2" ] || {
  echo "test: overlay service2 socket did not appear" >&2
  cat "$C115_DIR/svc2.err" >&2 || true
  exit 1
}
C115_TOKEN2_VALUE=$(cat "$C115_TOKEN2")

run_c115_host() {
  name=$1
  sock=$2
  token=$3
  work=$4
  script=$5
  shift 5
  mkdir -p "$C115_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$sock" --token-file "$token" --role edit \
    --work "$work" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$C115_STEPS/$name" --ppm "$C115_DIR/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$C115_DIR/$name.out" 2>"$C115_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: overlay host $name exited $rc" >&2
    cat "$C115_DIR/$name.out" "$C115_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$C115_DIR/$name.err" || {
    echo "test: overlay host $name missing ready stage" >&2
    cat "$C115_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$C115_DIR/$name.out"; then
    echo "test: overlay host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$C115_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$C115_DIR/$name.out"; then
    echo "test: overlay host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$C115_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe viewport + active pane geometry once with the real service layout.
printf 'open-file parser.go 1 1\nkey C-x C-f\ntext sub\nkey Escape\nman open body 1\nman wait 5000\nman status\n' \
  >"$C115_DIR/probe.txt"
run_c115_host probe "$C115_SOCK1" "$C115_TOKEN1" "$C115_WORK1" \
  "$C115_DIR/probe.txt"

node - "$C115_DIR/probe.out" "$C115_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const statusTop = Number(vp[7])
const margin = 0 * scale
const rowY = (r) => (top + (r + 0.5) * lineH) / scale
const colX = (c) => (margin + (c + 0.5) * cell) / scale
const xMid = colX(45)
const xHeader = colX(5)
const yHeader = rowY(0)
const xRow = (r) => xMid
const yRow = (r) => rowY(r)
const xOutside = 7
const xEdge = 2  // inside the frameless window 6px edge-resize grip
const yOutside = (top + 8 * lineH) / scale
const yOverlayOutside = (top - lineH / 2) / scale
const f = (n) => n.toFixed(3)
const at = (x, y) => f(x) + ' ' + f(y)
const write = (name, lines) => fs.writeFileSync(Path.join(dir, name), lines.join('\n') + '\n')

const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const activePanes = panes.filter(x => x[8] === '1')
const p = activePanes[activePanes.length - 1] || panes[panes.length - 1]
if (!p)
  throw new Error('missing active pane geometry')
const px = Number(p[1])
const py = Number(p[2])
const prows = Number(p[4])
const vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
const px0 = margin + Math.round(px * cell)
const py0 = top + py * lineH
const py1 = top + (py + prows) * lineH
const contentRows = vprows > 0 ? vprows : prows - hasTabs
const contentY0 = py0 + hasTabs * lineH
const contentBottom = Math.min(contentY0 + contentRows * lineH, Math.min(py1, statusTop))
const totalRows = contentRows
/* Search results live in a pane-local builtin buffer with no modeline row:
 * content row 0 is the header, rows 1.. are matches. */
const searchY = (r) => (py0 + (r + 0.5) * lineH) / scale
const textX0 = px0 + 6 * scale
const manY = (r) => (contentY0 + (r + 0.5) * lineH) / scale
const manX = (c) => (textX0 + (c + 0.5) * cell) / scale
if (totalRows < 6 || contentBottom <= contentY0)
  throw new Error('unexpected man pane geometry rows=' + totalRows)

// Prominent editable prompt panel geometry (todo 138): header row + full-width
// input row + under suggestion rows inside the active pane, shifting content.
const panelLines = text.split('\n').filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=open-file '))
const pLine = panelLines[panelLines.length - 1]
if (!pLine) throw new Error('missing open-file panel geometry in probe')
function pf(name) {
  const m = pLine.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  if (!m) throw new Error('panel geometry field missing: ' + name)
  return Number(m[1])
}
const panelX = pf('x'), panelY = pf('y'), panelW = pf('w'), panelH = pf('h')
const panelHeaderY = pf('header_y'), panelUnderY = pf('under_y')
const xPanel = (panelX + Math.floor(panelW * 0.3)) / scale
const yPanelHeader = (panelHeaderY + lineH / 2) / scale
const yPanelUnder = (r) => (panelUnderY + (r + 0.5) * lineH) / scale
const yPanelOutside = (panelY + panelH + lineH / 2) / scale
if (panelH < 2 * lineH) throw new Error('panel not multi-row: ' + panelH)

// Search results overlay: header row 0, rows 1.. matches.
write('search.txt', [
  'open-file parser.go 1 1',
  'search open literal',
  'search query findtoken',
  'search submit',
  'search wait 5000',
  'search status',
  'search next',
  'cursor-probe ' + at(xRow(2), searchY(2)),
  'cursor-probe ' + at(xHeader, searchY(0)),
  'click-at ' + at(xHeader, searchY(0)),
  'click-at ' + at(xRow(4), searchY(4)),
  'click-at ' + at(xEdge, yOutside),
  'click-at ' + at(xRow(2), searchY(2)),
  'search open literal',
  'search query zzznomatchzzz',
  'search submit',
  'search wait 5000',
  'click-at ' + at(xRow(1), searchY(1)),
  'key Escape',
])

// Open recent: 2 recents rows 1..2; file/open-dir prompt suggestions; empty.
write('files.txt', [
  'open-file parser.go 1 1',
  'open-file alpha.txt 1 1',
  'command run open recent',
  'cursor-probe ' + at(xRow(2), yRow(2)),
  'cursor-probe ' + at(xHeader, yHeader),
  'click-at ' + at(xHeader, yHeader),
  'click-at ' + at(xOutside, yOverlayOutside),
  'click-at ' + at(xRow(2), yRow(2)),
  'open-file parser.go 1 1',
  'key C-x C-f',
  'cursor-probe ' + at(xPanel, yPanelUnder(0)),
  'cursor-probe ' + at(xPanel, yPanelHeader),
  'click-at ' + at(xPanel, yPanelHeader),
  'click-at ' + at(xOutside, yPanelHeader),
  'text sub',
  'click-at ' + at(xPanel, yPanelUnder(0)),
  'click-at ' + at(xPanel, yPanelUnder(1)),
  'key C-x C-d',
  'text ../sub',
  'click-at ' + at(xPanel, yPanelUnder(0)),
  'open-file ../parser.go 1 1',
  'key C-x C-f',
  'text ../nonexistent',
  'click-at ' + at(xPanel, yPanelUnder(0)),
  'keys C-a C-k',
  'text esc',
  'click-at ' + at(xPanel, yPanelUnder(0)),
  'key Escape',
])

// Man viewer: body inline/footer links open printf, unsafe URL refuses.
const inlineX = manX(10)
const inlineY = manY(7)
const bodyNonX = manX(2)
const bodyNonY = manY(3)
const footerX = manX(11)
const footerY = manY(totalRows - 1)
const sectionsY = manY(totalRows - 2)
write('man.txt', [
  'man open body 1',
  'man wait 5000',
  'man status',
  'cursor-probe ' + at(inlineX, inlineY),
  'cursor-probe ' + at(manX(2), manY(0)),
  'cursor-probe ' + at(bodyNonX, bodyNonY),
  'cursor-probe ' + at(footerX, footerY),
  'click-at ' + at(manX(2), manY(0)),
  'click-at ' + at(manX(2), sectionsY),
  'click-at ' + at(bodyNonX, bodyNonY),
  'click-at ' + at(manX(2), footerY),
  'click-at ' + at(inlineX, inlineY),
  'man wait 5000',
  'man status',
  'man open body 1',
  'man wait 5000',
  'click-at ' + at(footerX, footerY),
  'man wait 5000',
  'man open weblink 1',
  'man wait 5000',
  'man status',
  'click-at ' + at(inlineX, inlineY),
  'man status',
])

// Session picker (2 sessions; row 2 selects ses_sub).
write('session.txt', [
  'session select ses_main',
  'key C-x l',
  'cursor-probe ' + at(xRow(2), yRow(2)),
  'cursor-probe ' + at(xHeader, yHeader),
  'click-at ' + at(xHeader, yHeader),
  'click-at ' + at(xOutside, yOverlayOutside),
  'click-at ' + at(xRow(2), yRow(2)),
])

// Attention buffer (pane-local builtin; modeline row 0, entry 0 row 1, so
// row 2 selects index 1 perm_2).
write('attention.txt', [
  'attention-buffer open',
  'cursor-probe ' + at(xRow(2), yRow(2)),
  'cursor-probe ' + at(xRow(8), yRow(8)),
  'click-at ' + at(xHeader, yHeader),
  'click-at ' + at(xOutside, yOutside),
  'click-at ' + at(xRow(2), yRow(2)),
  'attention-buffer open',
  'click-at ' + at(xRow(8), yRow(8)),
  'key Escape',
])
NODE

run_c115_host search "$C115_SOCK1" "$C115_TOKEN1" "$C115_WORK1" \
  "$C115_DIR/search.txt"
run_c115_host files "$C115_SOCK1" "$C115_TOKEN1" "$C115_WORK1" \
  "$C115_DIR/files.txt"
run_c115_host man "$C115_SOCK1" "$C115_TOKEN1" "$C115_WORK1" \
  "$C115_DIR/man.txt"
run_c115_host session "$C115_SOCK2" "$C115_TOKEN2" "$C115_WORK2" \
  "$C115_DIR/session.txt"
run_c115_host attention "$C115_SOCK2" "$C115_TOKEN2" "$C115_WORK2" \
  "$C115_DIR/attention.txt"

node - "$C115_DIR/search.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { pointers: [], cursors: [], selects: [], opens: [], reqs: [], searches: [], prompts: [], errors: [] }
for (const line of lines) {
  if (line.startsWith('info prompt_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info search_select ')) pending.selects.push(line)
  else if (line.startsWith('info search_open_result ')) pending.opens.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info search_')) pending.searches.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { pointers: [], cursors: [], selects: [], opens: [], reqs: [], searches: [], prompts: [], errors: [] }
    }
  }
}
function fail(msg) { console.error('test: overlay-search ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-8)))
}
function none(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (s[field].some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(s[field].filter(l => re.test(l))))
}
one(7, 'selects', /^info search_select action=next index=1 count=3 event=script$/, 'step7 next')
one(8, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step8 hand over result row')
one(9, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step9 default over header')
one(10, 'pointers', /^info prompt_pointer kind=search-results action=noop source=pointer row=0 index=-1 count=3 reason=header$/, 'step10 header consume')
none(10, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step10 header no request')
one(11, 'pointers', /^info prompt_pointer kind=search-results action=noop source=pointer row=4 index=-1 count=3 reason=blank$/, 'step11 blank consume')
none(11, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step11 blank no request')
none(12, 'pointers', /^info prompt_pointer kind=search-results /, 'step12 outside buffer no pointer')
none(12, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step12 outside no request')
one(13, 'pointers', /^info prompt_pointer kind=search-results action=activate source=pointer row=2 index=1 count=3 reason=row$/, 'step13 click row2')
one(13, 'selects', /^info search_select action=select index=1 count=3 event=pointer$/, 'step13 pointer select')
one(13, 'opens', /^info search_open_result index=1 line=2 col=4 ok=1 response_ok=1 code= source=pointer$/, 'step13 pointer open')
one(13, 'reqs', /op=open-file .*"path":"[^"]*searchtarget\.txt","line":2,"col":4,"replace":true/, 'step13 exact open request')
one(18, 'pointers', /^info prompt_pointer kind=search-results action=noop source=pointer row=1 index=-1 count=0 reason=no_match$/, 'step18 no-match consume')
none(18, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step18 no-match no request')
console.log('  prompt search pointer assertions PASS')
NODE

node - "$C115_DIR/files.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { pointers: [], cursors: [], prompts: [], completions: [], suggests: [], recents: [], results: [], reqs: [], errors: [] }
for (const line of lines) {
  if (line.startsWith('info prompt_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
  else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { pointers: [], cursors: [], prompts: [], completions: [], suggests: [], recents: [], results: [], reqs: [], errors: [] }
    }
  }
}
function fail(msg) { console.error('test: overlay-files ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-8)))
}
function none(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (s[field].some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(s[field].filter(l => re.test(l))))
}
one(3, 'prompts', /^info host_prompt active=1 kind=open-recent .* event=open$/, 'step3 open recent overlay')
one(4, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step4 recent row hand')
one(5, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step5 recent header default')
one(6, 'pointers', /^info prompt_pointer kind=open-recent action=noop source=pointer row=0 index=-1 count=0 reason=header$/, 'step6 recent header')
none(6, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step6 recent header no request')
one(7, 'pointers', /^info prompt_pointer kind=open-recent action=noop source=pointer .* reason=outside$/, 'step7 recent outside')
none(7, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step7 recent outside no request')
one(8, 'pointers', /^info prompt_pointer kind=open-recent action=activate source=pointer row=2 index=1 count=2 reason=row$/, 'step8 recent click row2')
one(8, 'results', /^info host_prompt_result kind=open-recent action=submit path="parser\.go" ok=1 response_ok=1 code=$/, 'step8 recent open result')
one(8, 'reqs', /op=open-file .*"path":"parser\.go","create":true,"replace":true/, 'step8 recent open request')
one(10, 'prompts', /^info host_prompt active=1 kind=open-file .* event=open$/, 'step10 open-file prompt')
one(11, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step11 suggestion hand')
one(12, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step12 prompt header default')
one(13, 'pointers', /^info prompt_pointer kind=open-file action=noop source=pointer row=0 index=-1 count=0 reason=header$/, 'step13 open-file header')
none(13, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step13 header no request')
one(14, 'pointers', /^info prompt_pointer kind=open-file action=noop source=pointer .* reason=outside$/, 'step14 open-file outside')
none(14, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step14 outside no request')
one(16, 'pointers', /^info prompt_pointer kind=open-file action=activate source=pointer row=2 index=0 count=1 reason=row$/, 'step16 dir row click')
one(16, 'prompts', /^info host_prompt active=1 kind=open-file .*text="sub\/" event=edit$/, 'step16 dir descend text')
none(16, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step16 dir descend no open request')
one(17, 'pointers', /^info prompt_pointer kind=open-file action=activate source=pointer row=3 index=1 count=2 reason=row$/, 'step17 file row click')
one(17, 'results', /^info host_prompt_result kind=open-file action=submit path="sub\/util\.go" ok=1 response_ok=1 code=$/, 'step17 file open result')
one(17, 'reqs', /op=open-file .*"path":"sub\/util\.go","replace":true/, 'step17 file open request')
one(18, 'prompts', /^info host_prompt active=1 kind=open-dir .* event=open$/, 'step18 open-dir prompt')
one(20, 'pointers', /^info prompt_pointer kind=open-dir action=activate source=pointer row=2 index=0 count=1 reason=row$/, 'step20 open-dir click')
one(20, 'results', /^info host_prompt_result kind=open-dir action=submit path="\.\.\/sub" ok=1 response_ok=1 code=$/, 'step20 open-dir result')
one(20, 'reqs', /op=open-dir .*"path":"\.\.\/sub","replace":true/, 'step20 open-dir request')
one(23, 'suggests', /^info host_prompt_suggest kind=open-file text="\.\.\/nonexistent" dir="\.\." partial="nonexistent" count=0 .*reason= event=edit$/, 'step23 outside missing suggest')
one(24, 'pointers', /^info prompt_pointer kind=open-file action=noop source=pointer row=2 index=-1 count=4 reason=recent$/, 'step24 recent header consume')
none(24, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step24 empty no request')
one(26, 'suggests', /^info host_prompt_suggest kind=open-file text="esc" dir="\." partial="esc" count=1 .*candidates="escape\/" .*reason= event=edit$/, 'step26 symlink suggest')
one(27, 'pointers', /^info prompt_pointer kind=open-file action=activate source=pointer row=2 index=0 count=1 reason=row$/, 'step27 symlink row click descend')
one(27, 'prompts', /^info host_prompt active=1 kind=open-file .*text="escape\/" event=edit$/, 'step27 symlink descend text')
none(27, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step27 symlink descend no request')
one(28, 'prompts', /^info host_prompt active=1 kind=open-file .*text="escape\/" event=cancel$/, 'step28 cancel')
console.log('  prompt recent/file/open-dir pointer assertions PASS')
NODE

node - "$C115_DIR/man.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { pointers: [], cursors: [], man: [], reqs: [], statuses: [], results: [] }
for (const line of lines) {
  if (line.startsWith('info man_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info man_')) pending.man.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_man_response ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { pointers: [], cursors: [], man: [], reqs: [], statuses: [], results: [] }
    }
  }
}
function fail(msg) { console.error('test: overlay-man ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-10)))
}
function none(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (s[field].some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(s[field].filter(l => re.test(l))))
}
one(3, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok lines=7 .*links=1 link_index=0 /, 'step3 body status')
one(4, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step4 inline link hand')
one(5, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step5 header default')
one(6, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step6 body default')
one(7, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step7 footer link hand')
one(8, 'pointers', /^info man_pointer action=noop source=pointer region=header reason=non_link link_index=-1 link_count=1$/, 'step8 header noop')
none(8, 'reqs', /op=(man|open-file|dir|set-point)\b/, 'step8 header no request')
one(9, 'pointers', /^info man_pointer action=noop source=pointer region=sections reason=non_link link_index=-1 link_count=1$/, 'step9 sections noop')
none(9, 'reqs', /op=(man|open-file|dir|set-point)\b/, 'step9 sections no request')
one(10, 'pointers', /^info man_pointer action=noop source=pointer region=body reason=non_link link_index=-1 link_count=1$/, 'step10 body noop')
none(10, 'reqs', /op=(man|open-file|dir|set-point)\b/, 'step10 body no request')
one(11, 'pointers', /^info man_pointer action=noop source=pointer region=footer reason=non_link link_index=-1 link_count=1$/, 'step11 footer prefix noop')
none(11, 'reqs', /op=(man|open-file|dir|set-point)\b/, 'step11 outside no request')
one(12, 'pointers', /^info man_pointer action=select source=pointer region=inline_link link_index=0 link_count=1$/, 'step12 inline select')
one(12, 'man', /^info man_open_link ok=1 link_index=0 link_count=1 has_section=1 line=6 source=pointer$/, 'step12 inline open')
one(12, 'man', /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=pointer$/, 'step12 inline request')
one(14, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok .*links=1 link_index=0 /, 'step14 printf status')
one(17, 'pointers', /^info man_pointer action=select source=pointer region=footer_link link_index=0 link_count=1$/, 'step17 footer select')
one(17, 'man', /^info man_open_link ok=1 link_index=0 link_count=1 has_section=1 line=6 source=pointer$/, 'step17 footer open')
one(17, 'man', /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=pointer$/, 'step17 footer request')
one(21, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok .*links=1 link_index=0 /, 'step21 weblink status')
one(22, 'pointers', /^info man_pointer action=select source=pointer region=inline_link link_index=0 link_count=1$/, 'step22 unsafe link select')
one(22, 'man', /^info man_open_link ok=0 reason=unsupported_link link_index=0 link_count=1 source=pointer$/, 'step22 unsafe link refused')
none(22, 'reqs', /op=man\b/, 'step22 unsafe link no request')
one(23, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok .*links=1 link_index=0 /, 'step23 still weblink')
console.log('  man pointer link assertions PASS')
NODE

node - "$C115_DIR/session.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { pointers: [], cursors: [], reqs: [], focus: [], switches: [], prompts: [] }
for (const line of lines) {
  if (line.startsWith('info prompt_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_focus ')) pending.focus.push(line)
  else if (line.startsWith('info session_switch ')) pending.switches.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { pointers: [], cursors: [], reqs: [], focus: [], switches: [], prompts: [] }
    }
  }
}
function fail(msg) { console.error('test: overlay-session ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-8)))
}
function none(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (s[field].some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(s[field].filter(l => re.test(l))))
}
one(2, 'prompts', /^info host_prompt active=1 kind=session-picker .* event=open$/, 'step2 picker open')
one(3, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step3 picker row hand')
one(4, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step4 picker header default')
one(5, 'pointers', /^info prompt_pointer kind=session-picker action=noop source=pointer row=0 index=-1 count=0 reason=header$/, 'step5 picker header')
none(5, 'reqs', /op=(focus|open-file|dir|set-point)\b/, 'step5 header no request')
one(6, 'pointers', /^info prompt_pointer kind=session-picker action=noop source=pointer .* reason=outside$/, 'step6 picker outside')
none(6, 'reqs', /op=(focus|open-file|dir|set-point)\b/, 'step6 outside no request')
one(7, 'pointers', /^info prompt_pointer kind=session-picker action=activate source=pointer row=2 index=1 count=2 reason=row$/, 'step7 picker row click')
one(7, 'reqs', /op=focus .*"session":"ses_sub"/, 'step7 focus ses_sub')
one(7, 'focus', /^info service_focus action=picker session=ses_sub view=view-2 ok=1 .* source=window actor=window$/, 'step7 focus log')
one(7, 'switches', /^info session_switch action=picker target=ses_sub view=view-2 ok=1 .* source=window actor=window$/, 'step7 switch log')
none(7, 'reqs', /op=(open-file|open-dir|dir|set-point)\b/, 'step7 no underlying request')
console.log('  session picker pointer assertions PASS')
NODE

node - "$C115_DIR/attention.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], focus: [], prompts: [], cursors: [], buffer: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info attention_focus ')) pending.focus.push(line)
  else if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], focus: [], prompts: [], cursors: [], buffer: [] }
    }
  }
}
function fail(msg) { console.error('test: overlay-attention ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-8)))
}
function none(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (s[field].some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(s[field].filter(l => re.test(l))))
}
one(1, 'reqs', /op=builtin base_seq=-?\d+ fields="action":"open","surface":"attention"$/, 'step1 attention buffer open request')
one(1, 'buffer', /^info attention_buffer_open ok=1 active=1 .* reused=0 source=/, 'step1 attention buffer open log')
none(1, 'prompts', /attention-overlay/, 'step1 not overlay prompt')
one(2, 'cursors', /^info host_cursor kind=pointer .* source=probe /, 'step2 attention row hand')
one(3, 'cursors', /^info host_cursor kind=default .* source=probe /, 'step3 attention blank default')
none(4, 'reqs', /op=(attention|open-file|dir|set-point)\b/, 'step4 modeline no attention request')
none(5, 'reqs', /op=(attention|open-file|dir|set-point)\b/, 'step5 outside no request')
one(6, 'buffer', /^info attention_buffer_select index=1 id=perm_2 kind=permission count=\d+ action=click source=pointer$/, 'step6 attention row select')
one(6, 'reqs', /op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_2"$/, 'step6 attention focus request')
one(6, 'focus', /^info attention_focus action=submit target=perm_2 selection=1 field=attention_id value=view-[0-9]+\|permission:perm_2 ok=1 .* source=window actor=window$/, 'step6 attention focus log')
one(7, 'buffer', /^info attention_buffer_open ok=1 active=1 .* reused=1 source=/, 'step7 attention buffer reopen')
none(8, 'reqs', /op=(attention|open-file|dir|set-point)\b/, 'step8 stale row no request')
console.log('  attention buffer pointer assertions PASS')
NODE

check_ppm_ink "$C115_STEPS/search/step-06.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/search/step-13.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/files/step-03.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/files/step-10.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/man/step-03.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/session/step-02.ppm" 800 400 100
check_ppm_ink "$C115_STEPS/attention/step-01.ppm" 800 400 100
if cmp -s "$C115_STEPS/search/step-06.ppm" "$C115_STEPS/search/step-07.ppm"; then
  echo "test: overlay search selection highlight PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/search/step-12.ppm" "$C115_STEPS/search/step-13.ppm"; then
  echo "test: overlay search click open PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/files/step-07.ppm" "$C115_STEPS/files/step-08.ppm"; then
  echo "test: overlay open-recent click PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/files/step-15.ppm" "$C115_STEPS/files/step-16.ppm"; then
  echo "test: overlay open-file descend PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/man/step-11.ppm" "$C115_STEPS/man/step-14.ppm"; then
  echo "test: overlay man inline link open PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/session/step-06.ppm" "$C115_STEPS/session/step-07.ppm"; then
  echo "test: overlay session picker click PPM did not change" >&2
  exit 1
fi
if cmp -s "$C115_STEPS/attention/step-05.ppm" "$C115_STEPS/attention/step-06.ppm"; then
  echo "test: overlay attention click PPM did not change" >&2
  exit 1
fi

for out in "$C115_DIR"/search.out "$C115_DIR"/files.out \
  "$C115_DIR"/man.out "$C115_DIR"/session.out \
  "$C115_DIR"/attention.out "$C115_DIR"/probe.out; do
  if grep -qF "$C115_TOKEN1_VALUE" "$out" ||
     grep -qF "$C115_TOKEN2_VALUE" "$out"; then
    echo "test: overlay token leaked into host logs: $out" >&2
    exit 1
  fi
done
if grep -q 'BODY_MARKER_XYZ\|PRINTF_TARGET_MARKER\|WEBLINK_BODY\|example\.com' \
  "$C115_DIR/man.out"; then
  echo "test: overlay man page/link text leaked into logs" >&2
  exit 1
fi
echo "test: PASS prompt overlays/pickers/man link pointer clicks + cursor/PPM/token under Weston"
