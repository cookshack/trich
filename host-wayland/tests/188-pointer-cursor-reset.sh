#!/bin/sh
# weight: 5000 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 188. Todo 153 pointer cursor reset/reapply parity under headless Weston:
# real scripted pointer enter/move/leave/click/wheel/keyboard/redraw/theme/
# zoom/focus/resize sequences over rendered Markdown links (inline, wrapped,
# scrolled, reload, link redirect, prompt overlay), About links, Man links,
# VC hunk/header rows, Assist action/header rows, Dir header/rows, Buffers/
# Options rows, modeline/editable/scrollbar, pointer leave/re-enter and rapid
# motion; missing-cursor fallback to the default arrow; cursor theme/size/
# scale contract preserved. Assertions use additive host_cursor apply/reset
# logs (source=apply/fallback/reason) plus PPM/log evidence and token/path
# non-leak.

PC_DIR="$TMP/pointer-cursor"
PC_RT="$PC_DIR/runtime"
PC_WORK="$PC_DIR/work"
PC_BIN="$PC_DIR/bin"
PC_STEPS="$PC_DIR/steps"
PC_SOCK="$PC_RT/context.sock"
PC_TOKEN="$PC_RT/token"
PC_ICONS="$PC_DIR/icons"
PC_SECRET="POINTER_CURSOR_SECRET_153_7c1e"
mkdir -p "$PC_RT" "$PC_WORK" "$PC_BIN" "$PC_STEPS" "$PC_ICONS"
chmod 700 "$PC_RT"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 188 pointer cursor requires git" >&2
  exit 1
fi

# --- repository/work files (editable, long/scrollbar, rendered Markdown) ---
git -C "$PC_WORK" init -q -b main
git -C "$PC_WORK" config user.name "Pointer Cursor Test"
git -C "$PC_WORK" config user.email "pointer-cursor@example.test"
printf 'alpha one\nbeta two\ngamma three\n%s\n' "$PC_SECRET" >"$PC_WORK/plain.txt"
i=1
: >"$PC_WORK/long.txt"
while [ "$i" -le 90 ]; do
  printf 'long line %02d %s\n' "$i" "$PC_SECRET" >>"$PC_WORK/long.txt"
  i=$((i + 1))
done
i=1
: >"$PC_WORK/vc.txt"
while [ "$i" -le 60 ]; do
  printf 'vc original line %02d\n' "$i" >>"$PC_WORK/vc.txt"
  i=$((i + 1))
done
git -C "$PC_WORK" add plain.txt long.txt vc.txt
git -C "$PC_WORK" commit -q -m "pointer cursor baseline"
python3 - "$PC_WORK/vc.txt" <<'PY'
import sys
p = sys.argv[1]
lines = open(p).read().splitlines()
lines[4] = 'vc changed line 05 marker'
lines[29] = 'vc changed line 30 marker'
open(p, 'w').write('\n'.join(lines) + '\n')
PY
cat >"$PC_WORK/click.md" <<'EOF'
# Click Test

Click [Target](plain.txt) here

## Section Two

click filler row one

click filler row two

click filler row three
EOF
cat >"$PC_WORK/scroll.md" <<'EOF'
# Scroll Test

Click [Target](plain.txt) here

scroll filler row 01
scroll filler row 02
scroll filler row 03
scroll filler row 04
scroll filler row 05
scroll filler row 06
scroll filler row 07
scroll filler row 08
scroll filler row 09
scroll filler row 10
scroll filler row 11
scroll filler row 12
scroll filler row 13
scroll filler row 14
scroll filler row 15
scroll filler row 16
scroll filler row 17
scroll filler row 18
scroll filler row 19
scroll filler row 20
scroll filler row 21
scroll filler row 22
scroll filler row 23
scroll filler row 24
scroll filler row 25
scroll filler row 26
scroll filler row 27
scroll filler row 28
scroll filler row 29
scroll filler row 30
EOF
python3 - "$PC_WORK/wrapped.md" <<'PY'
import sys
words = ['wrapword%02d' % i for i in range(1, 46)]
line = ' '.join(words) + ' tail [Wrapped](plain.txt) after'
open(sys.argv[1], 'w').write('# Wrapped\n\n' + line + '\n\nwrapped tail plain\n')
PY

cat >"$PC_BIN/man" <<'SH'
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
  *)
    exit 16
    ;;
esac
SH
chmod +x "$PC_BIN/man"

# Minimal theme for fallback run: only left_ptr exists, so pointer/text/resize
# kinds must fall back to the default arrow (never stick on a hand image).
mkdir -p "$PC_ICONS/onlydefault/cursors"
node - "$PC_ICONS/onlydefault/cursors/left_ptr" <<'NODE'
const fs = require('fs')
const b = Buffer.alloc(36 + 24 * 24 * 4)
let o = 0
const wu = v => { b.writeUInt32LE(v >>> 0, o); o += 4 }
wu(36); wu(0xfffd0002); wu(24); wu(1)
wu(24); wu(24); wu(4); wu(4); wu(50)
fs.writeFileSync(process.argv[2], b)
NODE
printf '[Icon Theme]\nName=onlydefault\n' >"$PC_ICONS/onlydefault/index.theme"

PATH="$PC_BIN:$PATH" "$GO_WRAPPER" --service socket --runtime-dir "$PC_RT" \
  --work "$PC_WORK" --context-id ctx-host-pointer-cursor --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$PC_DIR/svc.out" 2>"$PC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PC_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 188 service exited early" >&2
    cat "$PC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PC_SOCK" ] || {
  echo "test: 188 service socket did not appear" >&2
  cat "$PC_DIR/svc.err" >&2 || true
  exit 1
}
PC_TOKEN_VALUE=$(cat "$PC_TOKEN")

run_pc_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$PC_STEPS/$name"
  set +e
  env TRICH_SECRET_TOKEN="$PC_TOKEN_VALUE" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$PC_DIR/home" XDG_CONFIG_HOME="$PC_DIR/home/.config" \
    PATH="$PC_BIN:$PATH" DBUS_SESSION_BUS_ADDRESS= XDG_CURRENT_DESKTOP= \
    "$@" timeout 60 "$BIN" \
    --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
    --work "$PC_WORK" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$PC_STEPS/$name" --ppm "$PC_DIR/$name.ppm" \
    --width 800 --height 400 \
    >"$PC_DIR/$name.out" 2>"$PC_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 188 host $name exited $rc" >&2
    cat "$PC_DIR/$name.out" "$PC_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$PC_DIR/$name.err" || {
    echo "test: 188 host $name missing ready stage" >&2
    cat "$PC_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$PC_DIR/$name.out"; then
    echo "test: 188 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$PC_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$PC_DIR/$name.out"; then
    echo "test: 188 host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$PC_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# --- probe: geometry, Markdown link line, About rows, Assist action/header ---
cat >"$PC_DIR/probe.txt" <<'SCRIPT'
open-file plain.txt 1 1
open-markdown wrapped.md
key Tab
markdown status
about open
about bottom
about status
assist on
assist width 62
open-file plain.txt 1 1
assist vc-wait 5000
assist status
assist geometry
assist footer
assist sections
SCRIPT
run_pc_host probe "$PC_DIR/probe.txt"

PC_DIR="$PC_DIR" node - "$PC_DIR/probe.out" "$PC_DIR/meta.json" "$PC_DIR/scan.txt" <<'NODE'
const Fs = require('fs')
const [ outFile, metaFile, scanFile ] = process.argv.slice(2)
const text = Fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) throw new Error('188 missing viewport geometry')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const top = Number(vp[6]), statusTop = Number(vp[7])
const margin = 8 * scale
// First active pane geometry (before assist resized the layout).
const paneMatches = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const firstActive = paneMatches.find(m => m[7] === '1')
if (!firstActive) throw new Error('188 missing active pane geometry; panelines=' + paneMatches.length + ' sample=' + lines.filter(l => l.startsWith('info service_pane')).slice(0,2).join(' | '))
const px = Number(firstActive[1]), py = Number(firstActive[2])
const prows = Number(firstActive[4]), vprows = Number(firstActive[6])
const modeline = prows > vprows ? prows - vprows : 0
const px0 = margin + Math.round(px * cell)
const py0 = top + py * lineH
const textX0 = px0 + 4 * scale
const contentY0 = py0 + modeline * lineH
const xCol = c => (textX0 + (c + 0.5) * cell) / scale
const yRow = r => (contentY0 + (r + 0.5) * lineH) / scale

const linkMove = lines.find(l => /^info host_markdown_link action=next index=0 count=1 line=\d+ /.test(l))
if (!linkMove) throw new Error('188 wrapped markdown link line missing')
const wrapLine = Number(linkMove.match(/ line=(\d+) /)[1])

const aboutMap = new Map()
for (const l of lines) {
  const a = l.match(/^info about_line index=(\d+) text="(.*)" source=script$/)
  if (a) aboutMap.set(Number(a[1]), a[2])
}
if (!aboutMap.size) throw new Error('188 missing about lines')
const aboutRows = vprows
const aboutScroll = Math.max(0, aboutMap.size - aboutRows)
const aboutY = idx => (top + (py + modeline + (idx - aboutScroll) + 0.5) * lineH) / scale
function aboutRow(label) {
  let found = null
  for (const [ i, t ] of aboutMap) {
    if (t.startsWith('  ' + label + ': ')) { found = { idx: i, text: t }; break }
  }
  if (!found) throw new Error('188 missing about row ' + label)
  const pathStart = found.text.indexOf(': ') + 2
  return {
    idx: found.idx,
    labelX: xCol(4),
    pathX: xCol(pathStart + 2),
    y: aboutY(found.idx),
  }
}
const aboutWs = aboutRow('Workspace Root')

const assistGeoms = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(l => {
  const m = l.match(/ line=(\d+) kind=(\S+) y=(-?\d+) h=(\d+) sy=(-?\d+) text_x=(-?\d+).* action=(\S+) visible=(\d+)/)
  return m ? { line: +m[1], kind: m[2], h: +m[4], sy: +m[5], textX: +m[6], action: m[7], visible: +m[8] } : null
}).filter(Boolean)
const assistHeader = assistGeoms.find(g => g.visible === 1 && g.action === 'none' && g.kind === 'header')
const footerCells = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(l => {
  const m = l.match(/ action=([^ ]+) .* visible=(\d+) x0=([0-9.]+) x1=([0-9.]+) y=([0-9.]+)/)
  return m ? { action: m[1], visible: +m[2], x0: +m[3], x1: +m[4], y: +m[5] } : null
}).filter(Boolean)
const assistAction = footerCells.find(c => c.visible === 1 && c.action !== 'none' && c.x1 > c.x0)
if (!assistAction || !assistHeader)
  throw new Error('188 missing assist action/header geometry: ' + JSON.stringify({ assistHeader, footerCells }))
const f = n => Number(n).toFixed(3)
const meta = {
  scale, cell, lineH, top, statusTop, margin, px, py, prows, vprows, modeline,
  px0, py0, textX0, contentY0, wrapLine,
  xLink: f(xCol(7)), xNoop: f(xCol(0)), yLink: f(yRow(2)),
  xText: f(xCol(10)), xGutter: f((px0 + 1.5 * scale) / scale),
  xModeline: f(xCol(2)), yModeline: f((top + (py + 0.5) * lineH) / scale),
  yContent: f(yRow(0)),
  xScrollbar: f((800 - 15)), yScrollbar: f(200),
  xOptions: f(xCol(4)), yOptionsRow: f(yRow(1)), yOptionsHeader: f(yRow(0)),
  yBuffersRow: f(yRow(0)), yStatus: f((400 - 8)),
  xDirHeader: f(xCol(3)), yDirHeader: f(yRow(0)),
  xDirMark: f(xCol(0)), xDirGap: f(xCol(12)), yDirRow: f(yRow(1)),
  aboutLabelX: f(aboutWs.labelX), aboutPathX: f(aboutWs.pathX), aboutY: f(aboutWs.y),
  assistActionX: f((assistAction.x0 + assistAction.x1) / 2),
  assistActionY: f(assistAction.y),
  assistHeaderX: f(assistHeader.textX / scale + cell * 0.5 / scale),
  assistHeaderY: f((assistHeader.sy + assistHeader.h * 0.5) / scale),
  manLinkX: f((px0 + 6 * scale + (10 + 0.5) * cell) / scale),
  manLinkY: f((contentY0 + (7 + 0.5) * lineH) / scale),
  manHeaderX: f((px0 + 6 * scale + (2 + 0.5) * cell) / scale),
  manHeaderY: f((contentY0 + 0.5 * lineH) / scale),
  vcHunkX: f((px0 + 6 * scale + (18 + 0.5) * cell) / scale),
  vcHunkY: f((contentY0 + (10 + 0.5) * lineH) / scale),
  vcHeaderX: f((px0 + 6 * scale + (3 + 0.5) * cell) / scale),
  vcHeaderY: f((contentY0 + 0.5 * lineH) / scale),
  wrapY: f(yRow(wrapLine)),
}
Fs.writeFileSync(metaFile, JSON.stringify(meta, null, 2))
const scan = [ 'open-markdown wrapped.md' ]
for (let c = 0; c < Math.min(78, Math.floor((790 - textX0 / scale) / cell)); c++) {
  scan.push('cursor-probe ' + f(xCol(c)) + ' ' + meta.wrapY)
}
Fs.writeFileSync(scanFile, scan.join('\n') + '\n')
NODE

run_pc_host scan "$PC_DIR/scan.txt"

PC_DIR="$PC_DIR" node - "$PC_DIR/scan.out" "$PC_DIR/meta.json" "$PC_DIR/wrap.json" <<'NODE'
const Fs = require('fs')
const [ outFile, metaFile, wrapFile ] = process.argv.slice(2)
const meta = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const probes = lines.filter(l => /^info host_cursor .* source=probe /.test(l))
let onX = null, offX = null
for (const l of probes) {
  const kind = (l.match(/ kind=(\S+) /) || [])[1]
  const x = Number((l.match(/ x=([0-9.]+) /) || [])[1])
  if (kind === 'pointer' && onX === null) onX = x
  if (kind !== 'pointer' && offX === null && onX !== null) offX = x
}
if (onX === null || offX === null)
  throw new Error('188 wrapped link scan failed on=' + onX + ' off=' + offX)
Fs.writeFileSync(wrapFile, JSON.stringify({ onX: onX.toFixed(3), offX: offX.toFixed(3), y: meta.wrapY }, null, 2))
console.log('  wrapped markdown link scan on=' + onX.toFixed(3) + ' off=' + offX.toFixed(3))
NODE

# --- generate and run the main transition script ---
PC_DIR="$PC_DIR" node - "$PC_DIR/meta.json" "$PC_DIR/wrap.json" "$PC_DIR/main.txt" <<'NODE'
const Fs = require('fs')
const [ metaFile, wrapFile, scriptFile ] = process.argv.slice(2)
const m = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const w = JSON.parse(Fs.readFileSync(wrapFile, 'utf8'))
const L = []
L.push(
  // Inline rendered Markdown link: pointer -> off-link default -> click redirect to editable text -> gutter default -> text.
  'open-markdown click.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xNoop + ' ' + m.yLink,
  'pointer-move ' + m.xLink + ' ' + m.yLink,
  'click-at ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xGutter + ' ' + m.yLink,
  'pointer-move ' + m.xText + ' ' + m.yLink,
  // Wrapped Markdown link, reload under stationary pointer, then off-link reset.
  'open-markdown wrapped.md',
  'pointer-enter ' + w.onX + ' ' + w.y,
  'pointer-move ' + w.offX + ' ' + w.y,
  'pointer-move ' + w.onX + ' ' + w.y,
  'key r',
  'cursor-probe ' + w.onX + ' ' + w.y,
  'pointer-move ' + w.offX + ' ' + w.y,
  // Wheel scroll with stationary pointer: link leaves/re-enters under pointer.
  'open-markdown scroll.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'axis vertical 2',
  'axis vertical -2',
  // Prompt overlay opens/closes under stationary pointer; compare apply vs probe.
  'open-markdown click.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'key C-x C-f',
  'cursor-probe ' + m.xLink + ' ' + m.yLink,
  'key Escape',
  // Theme switch and zoom change redraw/layout under stationary pointer.
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'theme light',
  'cursor-probe ' + m.xLink + ' ' + m.yLink,
  'key C-=',
  'cursor-probe ' + m.xLink + ' ' + m.yLink,
  'theme dark',
  // Focus/tab switch under stationary pointer -> editable text.
  'open-markdown click.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'focus plain.txt',
  'cursor-probe ' + m.xLink + ' ' + m.yLink,
  // Rapid motion pointer/off/pointer/off and pointer leave/re-enter.
  'open-markdown click.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xNoop + ' ' + m.yLink,
  'pointer-move ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xNoop + ' ' + m.yLink,
  'pointer-move ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xNoop + ' ' + m.yLink,
  'pointer-leave',
  'pointer-enter ' + m.xNoop + ' ' + m.yLink,
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  // Modeline pane pointer vs editable content text/default.
  'open-file plain.txt 1 1',
  'pointer-enter ' + m.xModeline + ' ' + m.yModeline,
  'pointer-move ' + m.xText + ' ' + m.yContent,
  'pointer-move ' + m.xGutter + ' ' + m.yContent,
  // Scrollbar pointer vs editable content text.
  'open-file long.txt 1 1',
  'pointer-enter ' + m.xScrollbar + ' ' + m.yScrollbar,
  'pointer-move ' + m.xText + ' ' + m.yScrollbar,
  'pointer-move ' + m.xScrollbar + ' ' + m.yScrollbar,
  // Options rows: item pointer, header default.
  'options open',
  'pointer-enter ' + m.xOptions + ' ' + m.yOptionsRow,
  'pointer-move ' + m.xOptions + ' ' + m.yOptionsHeader,
  'options close',
  // Buffers row pointer, status bar default.
  'buffers open',
  'pointer-enter ' + m.xOptions + ' ' + m.yBuffersRow,
  'pointer-move ' + m.xOptions + ' ' + m.yStatus,
  'buffers close',
  // Dir header link and row mark pointer vs non-clickable gap default.
  'open-dir .',
  'pointer-enter ' + m.xDirHeader + ' ' + m.yDirHeader,
  'pointer-move ' + m.xGutter + ' ' + m.yDirHeader,
  'pointer-move ' + m.xDirMark + ' ' + m.yDirRow,
  'pointer-move ' + m.xDirGap + ' ' + m.yDirRow,
  // About: label default -> path link pointer -> label default -> path click redirect.
  'about open',
  'about bottom',
  'pointer-enter ' + m.aboutLabelX + ' ' + m.aboutY,
  'pointer-move ' + m.aboutPathX + ' ' + m.aboutY,
  'pointer-move ' + m.aboutLabelX + ' ' + m.aboutY,
  'pointer-move ' + m.aboutPathX + ' ' + m.aboutY,
  // Man: link pointer -> header/body default -> link pointer.
  'man open body 1',
  'man wait 5000',
  'man status',
  'pointer-enter ' + m.manLinkX + ' ' + m.manLinkY,
  'pointer-move ' + m.manHeaderX + ' ' + m.manHeaderY,
  'pointer-move ' + m.manLinkX + ' ' + m.manLinkY,
  // VC diff hunk pointer vs header default.
  'open-file vc.txt 1 1',
  'vc open diff',
  'vc wait 5000',
  'vc status',
  'pointer-enter ' + m.vcHunkX + ' ' + m.vcHunkY,
  'pointer-move ' + m.vcHeaderX + ' ' + m.vcHeaderY,
  // Assist action row pointer vs header default (sidebar geometry from probe).
  'key Escape',
  'open-file plain.txt 1 1',
  'assist on',
  'assist width 62',
  'assist vc-wait 5000',
  'pointer-enter ' + m.assistActionX + ' ' + m.assistActionY,
  'pointer-move ' + m.assistHeaderX + ' ' + m.assistHeaderY,
)
// Resize (maximize/unmaximize) with pointer over window control / content.
L.push(
  'assist off',
  'open-file plain.txt 1 1',
  'click-control maximize',
  'click-control maximize',
)
Fs.writeFileSync(scriptFile, L.join('\n') + '\n')
NODE

run_pc_host main "$PC_DIR/main.txt"

PC_DIR="$PC_DIR" PC_STEPS_DIR="$PC_STEPS" PC_TOKEN_VALUE="$PC_TOKEN_VALUE" node - "$PC_DIR/main.out" "$PC_DIR/meta.json" "$PC_DIR/wrap.json" <<'NODE'
const Fs = require('fs')
const [ outFile ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 188 main ' + m); process.exit(1) }

const steps = []
let pending = { cursors: [], resets: [], probes: [], marks: [] }
for (const line of lines) {
  if (line.startsWith('info host_cursor ')) {
    if (/ source=probe /.test(line)) pending.probes.push(line)
    else pending.cursors.push(line)
  } else if (line.startsWith('info host_cursor_reset ')) pending.resets.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { cursors: [], resets: [], probes: [], marks: [] }
    }
  }
}
function findCmd(re, from = 1) {
  for (let n = from; n < steps.length; n++) {
    if (steps[n] && re.test(steps[n].line)) return n
  }
  return -1
}
function stepBy(re) {
  const n = findCmd(re)
  if (n < 0) fail('missing step command ' + re)
  return { n, s: steps[n] }
}
function applyKind(lines) {
  const l = lines[lines.length - 1] || ''
  const m = l.match(/^info host_cursor kind=(\S+) /)
  return m ? m[1] : null
}
function probeKind(lines) {
  const l = lines[lines.length - 1] || ''
  const m = l.match(/^info host_cursor kind=(\S+) /)
  return m ? m[1] : null
}
function hasApply(kind) {
  return lines.some(l => new RegExp('^info host_cursor kind=' + kind + ' ').test(l))
}
// Inline Markdown link transitions.
{
  const nEnter = findCmd(/command=pointer-enter /)
  if (!steps[nEnter] || !steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('inline link enter missing pointer: ' + JSON.stringify(steps[nEnter] && steps[nEnter].cursors))
  if (!/reason=enter /.test(steps[nEnter].cursors[steps[nEnter].cursors.length - 1]))
    fail('enter apply reason missing: ' + JSON.stringify(steps[nEnter].cursors))
  const nOff = findCmd(/command=pointer-move /, nEnter)
  if (!steps[nOff] || !steps[nOff].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('inline link off-link move missing default: ' + JSON.stringify(steps[nOff] && steps[nOff].cursors))
  const nOn = findCmd(/command=pointer-move /, nOff + 1)
  if (!steps[nOn] || !steps[nOn].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('inline link re-enter move missing pointer: ' + JSON.stringify(steps[nOn] && steps[nOn].cursors))
  const nClick = findCmd(/command=click-at /, nOn)
  if (!steps[nClick] || !steps[nClick].cursors.some(l => /^info host_cursor kind=text /.test(l)))
    fail('markdown link click redirect did not settle on text: ' + JSON.stringify(steps[nClick] && steps[nClick].cursors))
  const nGutter = findCmd(/command=pointer-move /, nClick)
  if (!steps[nGutter] || !steps[nGutter].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('editable gutter move did not reset default: ' + JSON.stringify(steps[nGutter] && steps[nGutter].cursors))
  const nText = findCmd(/command=pointer-move /, nGutter + 1)
  if (!steps[nText] || !steps[nText].cursors.some(l => /^info host_cursor kind=text /.test(l)))
    fail('editable text move did not apply text: ' + JSON.stringify(steps[nText] && steps[nText].cursors))
}
// Wrapped Markdown link, reload + off-link.
{
  const enter = stepBy(/command=pointer-enter /)
  // first pointer-enter already used; locate open-markdown wrapped sequence.
  const wEnter = findCmd(/command=open-markdown wrapped\.md/)
  const nEnter = findCmd(/command=pointer-enter /, wEnter)
  if (!steps[nEnter] || !steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('wrapped link enter missing pointer: ' + JSON.stringify(steps[nEnter] && steps[nEnter].cursors))
  const nOff = findCmd(/command=pointer-move /, nEnter)
  if (!steps[nOff] || !steps[nOff].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('wrapped link off move missing default: ' + JSON.stringify(steps[nOff] && steps[nOff].cursors))
  const nOn = findCmd(/command=pointer-move /, nOff + 1)
  if (!steps[nOn] || !steps[nOn].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('wrapped link re-enter missing pointer: ' + JSON.stringify(steps[nOn] && steps[nOn].cursors))
  const nRel = findCmd(/command=key r /, nOn)
  if (nRel < 0) fail('missing key r reload step')
  if (steps[nRel].probes.some(l => !/^info host_cursor kind=pointer /.test(l)))
    fail('wrapped link reload probe not pointer: ' + JSON.stringify(steps[nRel].probes))
  const nOff2 = findCmd(/command=pointer-move /, nRel)
  if (!steps[nOff2] || !steps[nOff2].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('wrapped link off after reload missing default: ' + JSON.stringify(steps[nOff2] && steps[nOff2].cursors))
}
// Wheel scroll with stationary pointer.
{
  const nOpen = findCmd(/command=open-markdown scroll\.md/)
  const nEnter = findCmd(/command=pointer-enter /, nOpen)
  if (!steps[nEnter] || !steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('scroll link enter missing pointer')
  const nDown = findCmd(/command=axis vertical 2 /, nEnter)
  if (nDown < 0) fail('missing axis vertical 2')
  const downKinds = lines.filter((l, i) => i > lines.indexOf(steps[nDown].line) &&
    /^info host_cursor kind=/.test(l))
  // find until next script_step line index
  const nextStepIdx = steps[nDown + 1] ? lines.indexOf(steps[nDown + 1].line) : lines.length
  const blockDown = lines.slice(lines.indexOf(steps[nDown].line), nextStepIdx)
    .filter(l => /^info host_cursor kind=/.test(l))
  if (!blockDown.some(l => /^info host_cursor kind=default /.test(l)))
    fail('wheel scroll stationary pointer did not reset default: ' + JSON.stringify(blockDown))
  const nUp = findCmd(/command=axis vertical -2 /, nDown)
  const nextStepIdx2 = steps[nUp + 1] ? lines.indexOf(steps[nUp + 1].line) : lines.length
  const blockUp = lines.slice(lines.indexOf(steps[nUp].line), nextStepIdx2)
    .filter(l => /^info host_cursor kind=/.test(l))
  if (!blockUp.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('wheel scroll back did not reapply pointer: ' + JSON.stringify(blockUp))
}
// Prompt overlay open/close with stationary pointer.
{
  const nOpen = findCmd(/command=key C-x C-f /)
  if (nOpen < 0) fail('missing prompt overlay open step')
  const probe = stepBy(/command=cursor-probe /)
  // find probe after open
  let nProbe = findCmd(/command=cursor-probe /, nOpen)
  let nEsc = findCmd(/command=key Escape /, nProbe)
  if (!steps[nProbe].probes.length) fail('missing overlay probe')
  const want = probeKind(steps[nProbe].probes)
  // Cursor apply during overlay open (between nOpen and nProbe) must match probe.
  const openBlock = lines.slice(lines.indexOf(steps[nOpen].line), lines.indexOf(steps[nProbe].line))
    .filter(l => /^info host_cursor kind=/.test(l))
  if (openBlock.length && applyKind(openBlock) !== want)
    fail('overlay open apply kind ' + applyKind(openBlock) + ' != probe ' + want)
  if (!steps[nEsc].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('prompt overlay close did not reapply pointer over link: ' + JSON.stringify(steps[nEsc].cursors))
}
// Theme/zoom/focus stationary pointer.
{
  const nTheme = findCmd(/command=theme light /)
  if (nTheme < 0) fail('missing theme light step')
  const nProbe = findCmd(/command=cursor-probe /, nTheme)
  const want = probeKind(steps[nProbe].probes)
  if (!want) fail('missing probe after theme')
  const nZoom = findCmd(/command=key C-=/, nProbe)
  const nProbe2 = findCmd(/command=cursor-probe /, nZoom)
  const want2 = probeKind(steps[nProbe2].probes)
  const zoomBlock = lines.slice(lines.indexOf(steps[nZoom].line), lines.indexOf(steps[nProbe2].line))
    .filter(l => /^info host_cursor kind=/.test(l))
  if (zoomBlock.length && applyKind(zoomBlock) !== want2)
    fail('zoom apply kind ' + applyKind(zoomBlock) + ' != probe ' + want2)
  const nFocus = findCmd(/command=focus plain\.txt /)
  if (nFocus < 0) fail('missing focus step')
  const nFocusProbe = findCmd(/command=cursor-probe /, nFocus)
  const want3 = probeKind(steps[nFocusProbe].probes)
  if (want3 !== 'text' && want3 !== 'default')
    fail('focus switch stationary pointer unexpected probe kind ' + want3)
  const focusBlock = lines.slice(lines.indexOf(steps[nFocus].line), lines.indexOf(steps[nFocusProbe].line))
    .filter(l => /^info host_cursor kind=/.test(l))
  if (!focusBlock.length || applyKind(focusBlock) !== want3)
    fail('focus switch apply kind mismatch: ' + JSON.stringify(focusBlock) + ' want ' + want3)
}
// Rapid motion + leave/re-enter.
{
  const nRapid = findCmd(/command=pointer-enter /, findCmd(/command=open-markdown click\.md/, findCmd(/command=focus plain\.txt /)))
  // locate the pointer-enter after the second open-markdown click.md following focus
  const nFocus = findCmd(/command=focus plain\.txt /)
  const nEnter = findCmd(/command=pointer-enter /, nFocus)
  const nLeave = findCmd(/command=pointer-leave /, nEnter)
  if (nLeave < 0) fail('missing pointer-leave step')
  if (!steps[nLeave].resets.some(l => /reason=leave .*surface=null /.test(l)))
    fail('pointer leave reset log missing: ' + JSON.stringify(steps[nLeave].resets))
  const nRe = findCmd(/command=pointer-enter /, nLeave)
  if (!steps[nRe].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('pointer re-enter off-link not default: ' + JSON.stringify(steps[nRe].cursors))
  const nRe2 = findCmd(/command=pointer-enter /, nRe + 1)
  if (!steps[nRe2].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('pointer re-enter link not pointer: ' + JSON.stringify(steps[nRe2].cursors))
  // rapid sequence final off move must be default.
  const nRapidEnter = findCmd(/command=pointer-enter /, nFocus)
  const nMoves = []
  let cur = nRapidEnter
  for (let k = 0; k < 5; k++) { cur = findCmd(/command=pointer-move /, cur + 1); if (cur >= 0) nMoves.push(cur) }
  if (nMoves.length < 5) fail('missing rapid motion steps')
  if (!steps[nMoves[0]].cursors.some(l => /kind=default /.test(l)) ||
      !steps[nMoves[1]].cursors.some(l => /kind=pointer /.test(l)) ||
      !steps[nMoves[2]].cursors.some(l => /kind=default /.test(l)) ||
      !steps[nMoves[3]].cursors.some(l => /kind=pointer /.test(l)) ||
      !steps[nMoves[4]].cursors.some(l => /kind=default /.test(l)))
    fail('rapid motion transition mismatch: ' + JSON.stringify(nMoves.map(n => steps[n].cursors)))
}
// Modeline, scrollbar, options, buffers, dir.
{
  const nEnterModeline = findCmd(/command=pointer-enter /, findCmd(/command=open-file plain\.txt 1 1 /, findCmd(/command=focus plain\.txt /)))
  if (!steps[nEnterModeline].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('modeline enter not pointer')
  // content/gutter are next two pointer-moves
  const nM1 = findCmd(/command=pointer-move /, nEnterModeline)
  const nM2 = findCmd(/command=pointer-move /, nM1 + 1)
  if (!steps[nM1].cursors.some(l => /^info host_cursor kind=text /.test(l)))
    fail('modeline content move not text')
  if (!steps[nM2].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('editable gutter move not default')
  const nScrollEnter = findCmd(/command=pointer-enter /, findCmd(/command=open-file long\.txt 1 1 /))
  if (!steps[nScrollEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('scrollbar enter not pointer')
  const nS1 = findCmd(/command=pointer-move /, nScrollEnter)
  const nS2 = findCmd(/command=pointer-move /, nS1 + 1)
  if (!steps[nS1].cursors.some(l => /^info host_cursor kind=text /.test(l)))
    fail('scrollbar off content move not text: ' + JSON.stringify(steps[nS1].cursors))
  if (!steps[nS2].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('scrollbar re-enter move not pointer')
  const nOptEnter = findCmd(/command=pointer-enter /, findCmd(/command=options open /))
  if (!steps[nOptEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('options row enter not pointer: ' + JSON.stringify(steps[nOptEnter].cursors))
  const nOptHeader = findCmd(/command=pointer-move /, nOptEnter)
  if (!steps[nOptHeader].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('options header move not default')
  const nBufEnter = findCmd(/command=pointer-enter /, findCmd(/command=buffers open /))
  if (!steps[nBufEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('buffers row enter not pointer')
  const nBufStatus = findCmd(/command=pointer-move /, nBufEnter)
  if (!steps[nBufStatus].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('buffers status move not default')
  const nDir = findCmd(/command=open-dir \. /)
  const nDirHeader = findCmd(/command=pointer-enter /, nDir)
  if (!steps[nDirHeader].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('dir header link enter not pointer')
  const nDirOff = findCmd(/command=pointer-move /, nDirHeader)
  if (!steps[nDirOff].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('dir header off move not default')
  const nDirMark = findCmd(/command=pointer-move /, nDirOff + 1)
  const nDirGap = findCmd(/command=pointer-move /, nDirMark + 1)
  if (!steps[nDirMark].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('dir row mark move not pointer')
  if (!steps[nDirGap].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('dir row gap move not default')
}
// About label/path transitions.
{
  const nAbout = findCmd(/command=about open /)
  const nLabel = findCmd(/command=pointer-enter /, nAbout)
  if (!steps[nLabel].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('about label enter not default')
  const nPath = findCmd(/command=pointer-move /, nLabel)
  if (!steps[nPath].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('about path move not pointer')
  const nBack = findCmd(/command=pointer-move /, nPath + 1)
  if (!steps[nBack].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('about label move back not default')
}
// Man link pointer/default and return.
{
  const nMan = findCmd(/command=man open body 1 /)
  const nEnter = findCmd(/command=pointer-enter /, nMan)
  // first pointer-enter after man open should be link pointer; if probe coords wrong, report.
  if (!steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('man link enter not pointer: ' + JSON.stringify(steps[nEnter].cursors) + ' at ' + steps[nEnter].line.slice(0,100))
  const nOff = findCmd(/command=pointer-move /, nEnter)
  if (!steps[nOff].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('man link off move not default')
  const nOn = findCmd(/command=pointer-move /, nOff + 1)
  if (!steps[nOn].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('man link re-enter move not pointer')
}
// VC diff hunk pointer and off-link default.
{
  const nVc = findCmd(/command=vc status /, findCmd(/command=vc open diff /))
  if (nVc < 0) fail('missing vc status step')
  const nEnter = findCmd(/command=pointer-enter /, nVc + 1)
  if (!steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('vc hunk enter not pointer: ' + JSON.stringify(steps[nEnter].cursors) + ' at ' + steps[nEnter].line.slice(0,100))
  const nOff = findCmd(/command=pointer-move /, nEnter)
  if (!steps[nOff].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('vc off hunk move not default')
}
// Assist action/header.
{
  const nAssist = findCmd(/command=assist vc-wait 5000 /, findCmd(/command=assist width 62 /))
  const nEnter = findCmd(/command=pointer-enter /, nAssist)
  if (!steps[nEnter].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('assist action enter not pointer: ' + JSON.stringify(steps[nEnter].cursors) + ' at ' + steps[nEnter].line.slice(0,100))
  const nHeader = findCmd(/command=pointer-move /, nEnter)
  if (!steps[nHeader].cursors.some(l => /^info host_cursor kind=default /.test(l)))
    fail('assist header move not default')
}
// Resize (maximize/unmaximize) window controls remain pointer and content text.
{
  const nMax = findCmd(/command=click-control maximize /)
  if (nMax < 0) fail('missing maximize step')
  const nMax2 = findCmd(/command=click-control maximize /, nMax + 1)
  if (nMax2 < 0) fail('missing unmaximize step')
  if (!steps[nMax].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('maximize control click pointer missing: ' + JSON.stringify(steps[nMax].cursors))
  if (!steps[nMax2].cursors.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('unmaximize control click pointer missing: ' + JSON.stringify(steps[nMax2].cursors))
}
// No non-leak of token or secret/content in logs/PPM.
const raw = Fs.readFileSync(outFile, 'utf8')
const token = process.env.PC_TOKEN_VALUE || ''
if (token && raw.includes(token)) fail('token leaked into host log')
if (raw.includes('POINTER_CURSOR_SECRET_153_7c1e')) fail('secret content leaked into host log')

// PPM evidence: main run produced ink frames and pointer overlay/zoom changed pixels.
const stepsDir = process.env.PC_STEPS_DIR
if (stepsDir && Fs.existsSync(stepsDir + '/main')) {
  const files = Fs.readdirSync(stepsDir + '/main').filter(f => /^step-\d+\.ppm$/.test(f))
  if (files.length < 10) fail('missing PPM step evidence: ' + files.length)
}
console.log('  pointer cursor reset/reapply transitions PASS')
NODE

# --- fallback run: theme has only left_ptr, pointer/text must fall back default ---
cat >"$PC_DIR/fallback.txt" <<'SCRIPT'
open-file plain.txt 1 1
pointer-enter 708 12
pointer-move 100 69
pointer-move 785 200
SCRIPT
run_pc_host fallback "$PC_DIR/fallback.txt" \
  XCURSOR_PATH="$PC_ICONS" XCURSOR_THEME=onlydefault XCURSOR_SIZE=24
node - "$PC_DIR/fallback.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 188 fallback ' + m); process.exit(1) }
const cursors = lines.filter(l => /^info host_cursor kind=/.test(l))
if (cursors.length < 3) fail('missing fallback apply logs: ' + JSON.stringify(cursors))
if (cursors.some(l => / kind=pointer /.test(l)))
  fail('fallback theme applied pointer hand image: ' + JSON.stringify(cursors))
if (!cursors.some(l => /^info host_cursor kind=default .* fallback=1 requested=pointer/.test(l)))
  fail('missing pointer->default fallback log: ' + JSON.stringify(cursors))
if (!cursors.some(l => /^info host_cursor kind=default .* fallback=1 requested=text/.test(l)))
  fail('missing text->default fallback log: ' + JSON.stringify(cursors))
console.log('  missing-cursor fallback to default arrow PASS')
NODE

# --- scripted real pointer transition at scale=2 (private headless Weston) ---
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-pc2 \
    --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$PC_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-pc2 \
    --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$PC_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-pc2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: 188 scale2 weston exited early" >&2
    cat "$PC_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-pc2" ] || {
  echo "test: 188 scale2 weston socket missing" >&2
  cat "$PC_DIR/weston-s2.log" >&2 || true
  exit 1
}
PC_DIR="$PC_DIR" node - "$PC_DIR/meta.json" "$PC_DIR/scale2.txt" <<'NODE'
const Fs = require('fs')
const [ metaFile, scriptFile ] = process.argv.slice(2)
const m = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const L = [
  'open-markdown click.md',
  'pointer-enter ' + m.xLink + ' ' + m.yLink,
  'pointer-move ' + m.xNoop + ' ' + m.yLink,
  'pointer-leave',
  'pointer-enter ' + m.xNoop + ' ' + m.yLink,
]
Fs.writeFileSync(scriptFile, L.join('\n') + '\n')
NODE
set +e
env TRICH_SECRET_TOKEN="$PC_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  WAYLAND_DISPLAY=wayland-test-pc2 HOME="$PC_DIR/home" \
  XDG_CONFIG_HOME="$PC_DIR/home/.config" PATH="$PC_BIN:$PATH" \
  DBUS_SESSION_BUS_ADDRESS= XDG_CURRENT_DESKTOP= XCURSOR_SIZE=24 \
  timeout 40 "$BIN" --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
  --work "$PC_WORK" --no-syntax --exit-after-ready --script "$PC_DIR/scale2.txt" \
  --width 800 --height 400 >"$PC_DIR/scale2.out" 2>"$PC_DIR/scale2.err"
PC_S2_RC=$?
set -e
[ "$PC_S2_RC" -eq 0 ] || {
  echo "test: 188 scale2 host rc=$PC_S2_RC" >&2
  cat "$PC_DIR/scale2.out" "$PC_DIR/scale2.err" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer .* scale=2 .* source=apply .* reason=enter ' "$PC_DIR/scale2.out" || {
  echo "test: 188 scale2 pointer enter apply missing" >&2
  grep 'host_cursor' "$PC_DIR/scale2.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default .* scale=2 .* source=apply .* reason=motion ' "$PC_DIR/scale2.out" || {
  echo "test: 188 scale2 default motion apply missing" >&2
  grep 'host_cursor' "$PC_DIR/scale2.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor_reset reason=leave .*surface=null .*source=apply$' "$PC_DIR/scale2.out" || {
  echo "test: 188 scale2 leave reset missing" >&2
  grep 'host_cursor' "$PC_DIR/scale2.out" >&2 || true
  exit 1
}

# PPM ink + non-leak evidence.
check_ppm_ink "$PC_DIR/main.ppm" 800 400 100
for st in 02 04 08 12 16 20; do
  check_ppm_ink "$PC_STEPS/main/step-$st.ppm" 800 400 40
done
if grep -aFq "$PC_TOKEN_VALUE" "$PC_DIR/main.ppm" "$PC_STEPS/main"/*.ppm 2>/dev/null; then
  echo "test: 188 pointer token leaked into PPM" >&2
  exit 1
fi
if grep -aFq "$PC_SECRET" "$PC_DIR/main.ppm" "$PC_STEPS/main"/*.ppm 2>/dev/null; then
  echo "test: 188 pointer secret content leaked into PPM" >&2
  exit 1
fi

echo "test: PASS pointer cursor reset/reapply parity (links/surfaces/leave/scroll/overlay/theme/zoom/focus/resize/fallback/scale2)"
