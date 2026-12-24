#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 135. Man page styled rendering: service style spans (headings/bold/italic/
# underline/links/normal + SGR color) render with Trich palette colors (headings
# in --clr-nb0/SYN_TYPE blue, bold emphasis in text_emph, etc.) instead of
# uniform all-bold text, in dark and light themes, while pointer link
# hit-testing geometry still lands exactly.
S135_DIR="$TMP/man-style"
S135_RUNTIME="$S135_DIR/runtime"
S135_WORK="$S135_DIR/work"
S135_FAKEBIN="$S135_DIR/bin"
S135_SOCK="$S135_RUNTIME/context.sock"
S135_TOKEN="$S135_RUNTIME/token"
S135_STEPS="$S135_DIR/steps"
mkdir -p "$S135_RUNTIME" "$S135_WORK" "$S135_FAKEBIN" "$S135_STEPS"
chmod 700 "$S135_RUNTIME"
cat >"$S135_FAKEBIN/man" <<'FAKE'
#!/bin/sh
isw=0
hass=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  [ "$a" = "-s" ] && hass=1
  last="$a"
done
case "$last" in
  stylepage)
    if [ "$isw" = 1 ]; then
      if [ "$hass" = 1 ]; then printf '/fake/man1/stylepage.1.gz\n'; else printf '/fake/man1/stylepage.1.gz\n'; fi
      exit 0
    fi
    printf 'STYLE(1)                      User Commands                     STYLE(1)\n\n'
    printf 'N\bNA\bAM\bME\bE\n'
    printf '       style - STYLE_BODY_MARKER\n\n'
    printf 'D\bDE\bES\bSC\bCR\bRI\bIP\bPT\bTI\bIO\bON\bN\n'
    printf '       normal b\bbo\bol\bld\bd and _\bi_\bt_\ba_\bl and _\bb\bb_\bo\bo_\bt\bt_\bh\bh see printf(3).\n'
    printf '       \033[31mredalert\033[39m plain text\n\n'
    printf 'OPTIONS\n'
    printf '       option text with \033[1mbold\033[22m and \033[4munder\033[24m style\n'
    printf '       last normal line marker\n\n'
    printf 'SEE ALSO\n'
    printf '       printf(3), https://example.com/style\n'
    exit 0
    ;;
  printf)
    if [ "$isw" = 1 ]; then printf '/fake/man3/printf.3.gz\n'; exit 0; fi
    printf 'PRINTF(3)                     Library Functions                    PRINTF(3)\n\n'
    printf 'N\bNA\bAM\bME\bE\n'
    printf '       printf - PRINTF_TARGET_MARKER\n\n'
    printf 'SEE ALSO\n'
    printf '       stylepage(1)\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
FAKE
chmod +x "$S135_FAKEBIN/man"

PATH="$S135_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S135_RUNTIME" --work "$S135_WORK" \
  --context-id ctx-host-man-style --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$S135_DIR/svc.out" 2>"$S135_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S135_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: man style service exited early" >&2
    cat "$S135_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S135_SOCK" ] || {
  echo "test: man style socket did not appear" >&2
  cat "$S135_DIR/svc.err" >&2 || true
  exit 1
}
S135_TOKEN_VALUE=$(cat "$S135_TOKEN")

run_s135_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$S135_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$S135_SOCK" --token-file "$S135_TOKEN" \
    --role edit --work "$S135_WORK" --no-syntax --exit-after-ready \
    --script "$script" --ppm-step-dir "$S135_STEPS/$name" \
    --ppm "$S135_DIR/$name.ppm" --width 800 --height 400 "$@" \
    >"$S135_DIR/$name.out" 2>"$S135_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: man style host $name exited $rc" >&2
    cat "$S135_DIR/$name.out" "$S135_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$S135_DIR/$name.err" || {
    echo "test: man style host $name missing ready stage" >&2
    cat "$S135_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$S135_DIR/$name.out"; then
    echo "test: man style host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$S135_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$S135_DIR/$name.out"; then
    echo "test: man style host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$S135_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe viewport/active pane geometry once, then derive the inline printf(3)
# link click cell from the plain line text.
cat >"$S135_DIR/probe.txt" <<'SCRIPT'
man open stylepage 1
man wait 5000
man status
SCRIPT
run_s135_host probe "$S135_DIR/probe.txt" --theme dark

node - "$S135_DIR/probe.out" "$S135_DIR/script.txt" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const statusTop = Number(vp[7])
const margin = 8 * scale
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const activePanes = panes.filter(x => x[8] === '1')
const p = activePanes[activePanes.length - 1] || panes[panes.length - 1]
if (!p)
  throw new Error('missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), prows = Number(p[4]), vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
const px0 = margin + Math.round(px * cell)
const py0 = top + py * lineH
const py1 = top + (py + prows) * lineH
const contentRows = vprows > 0 ? vprows : prows - hasTabs
const contentY0 = py0 + hasTabs * lineH
if (contentRows < 4)
  throw new Error('unexpected man pane rows ' + contentRows)
const textX0 = px0 + 6 * scale
// Body line 6 is "       normal bold and ital and both see printf(3)." with
// the inline link at display/byte column 41; click inside its cell range.
const linkCol = 43
const linkLine = 6
const x = (textX0 + (linkCol + 0.5) * cell) / scale
const y = (contentY0 + (1 + linkLine + 0.5) * lineH) / scale
const f = n => n.toFixed(3)
fs.writeFileSync(scriptFile, [
  'man open stylepage 1',
  'man wait 5000',
  'man status',
  'click-at ' + f(x) + ' ' + f(y),
  'man wait 5000',
  'man status',
].join('\n') + '\n')
NODE

run_s135_host dark "$S135_DIR/script.txt" --theme dark
run_s135_host light "$S135_DIR/script.txt" --theme light

for theme in dark light; do
  node - "$S135_DIR/$theme.out" "$theme" <<'NODE'
const fs = require('fs')
const [ outFile, theme ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = []
let pending = { man: [], pointers: [], reqs: [], svcs: [] }
for (const line of lines) {
  if (line.startsWith('info man_')) pending.man.push(line)
  else if (line.startsWith('info service_man_response ')) pending.svcs.push(line)
  else if (line.startsWith('info service_response ')) pending.svcs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { man: [], pointers: [], reqs: [], svcs: [] }
    }
  }
}
function fail(msg) { console.error('test: man style ' + theme + ' ' + msg); process.exit(1) }
function one(n, field, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s[field].some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s[field].slice(-10)))
}
one(1, 'man', /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'style request')
one(3, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok lines=15 line_count=15 .*sections=4 .*links=3 /, 'style status')
one(4, 'man', /^info man_pointer action=select source=pointer region=inline_link link_index=0 link_count=3$/, 'inline link click selects')
one(4, 'man', /^info man_open_link ok=1 link_index=0 link_count=3 has_section=1 line=6 source=pointer$/, 'inline link open')
one(4, 'man', /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=pointer$/, 'inline link printf request')
one(6, 'man', /^info man_status active=1 .*have_result=1 ok=1 status=ok lines=7 line_count=7 .*sections=2 .*links=1 /, 'linked page status')
console.log('  man style ' + theme + ' link click assertions PASS')
NODE
done

node - "$S135_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad ppm magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function fail(msg) { console.error('test: man style PPM ' + msg); process.exit(1) }
function geometry(outFile) {
  const text = fs.readFileSync(outFile, 'utf8')
  const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vp) throw new Error('missing viewport geometry')
  const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
  const top = Number(vp[6]), statusTop = Number(vp[7])
  const margin = 8 * scale
  const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
  const active = panes.filter(x => x[8] === '1')
  const p = active[active.length - 1] || panes[panes.length - 1]
  if (!p) throw new Error('missing active pane geometry')
  const px0 = margin + Math.round(Number(p[1]) * cell)
  const py0 = top + Number(p[2]) * lineH
  const py1 = top + (Number(p[2]) + Number(p[4])) * lineH
  const hasTabs = Number(p[4]) > 1 && Number(p[6]) < Number(p[4]) ? 1 : 0
  const contentRows = Number(p[6]) > 0 ? Number(p[6]) : Number(p[4]) - hasTabs
  const contentY0 = py0 + hasTabs * lineH
  const contentBottom = Math.min(contentY0 + contentRows * lineH, Math.min(py1, statusTop))
  const totalRows = contentRows
  const pageRows = totalRows >= 4 ? totalRows - 3 : (totalRows > 1 ? totalRows - 1 : 1)
  const textX0 = px0 + 6 * scale
  const paneW = Number(p[3]) * cell
  return {
    x0: textX0 + 4 * scale,
    x1: Math.min(px0 + paneW - 8 * scale, 800 * scale),
    y0: contentY0 + lineH,
    y1: Math.min(contentY0 + (1 + pageRows) * lineH, contentBottom),
  }
}
const geom = geometry(Path.join(dir, 'probe.out'))
function stepFor(outFile, needle) {
  const text = fs.readFileSync(outFile, 'utf8')
  const lines = text.split('\n')
  const steps = []
  let pending = []
  for (const line of lines) {
    if (line.startsWith('info man_status ')) pending.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = pending.slice()
        pending = []
      }
    }
  }
  for (const [ n, list ] of Object.entries(steps))
    if (list.some(l => needle.test(l)))
      return Number(n)
  throw new Error('missing step for ' + needle)
}
const palettes = {
  dark: {
    bg: [ 0, 43, 54 ],
    primary: [ 147, 161, 161 ],
    emph: [ 253, 246, 227 ],
    heading: [ 38, 139, 210 ],
    dim: [ 131, 148, 150 ],
    link: [ 108, 113, 196 ],
    red: [ 220, 50, 47 ],
  },
  light: {
    bg: [ 253, 246, 227 ],
    primary: [ 88, 110, 117 ],
    emph: [ 0, 43, 54 ],
    heading: [ 38, 139, 210 ],
    dim: [ 101, 123, 131 ],
    link: [ 108, 113, 196 ],
    red: [ 220, 50, 47 ],
  },
}
for (const theme of [ 'dark', 'light' ]) {
  const out = Path.join(dir, theme + '.out')
  const step = stepFor(out, /lines=15 line_count=15 .*sections=4 /)
  const file = Path.join(dir, 'steps', theme, 'step-' + String(step).padStart(2, '0') + '.ppm')
  const im = readPPM(file)
  const pal = palettes[theme]
  const n = {}
  for (const key of [ 'bg', 'primary', 'emph', 'heading', 'dim', 'link', 'red' ])
    n[key] = count(im, pal[key], geom.x0, geom.y0, geom.x1, geom.y1)
  console.log('  man style ' + theme + ' PPM body pixels ' +
              Object.entries(n).map(([k, v]) => k + '=' + v).join(' '))
  if (n.bg <= 1000)
    fail(theme + ' body background missing ' + n.bg)
  if (n.primary < 20)
    fail(theme + ' normal body text color missing primary=' + n.primary)
  if (n.emph < 10)
    fail(theme + ' bold/emphasis color missing emph=' + n.emph)
  if (n.heading < 10)
    fail(theme + ' heading blue missing heading=' + n.heading)
  if (n.dim < 2)
    fail(theme + ' italic/underline dim color missing dim=' + n.dim)
  if (n.link < 2)
    fail(theme + ' link color missing link=' + n.link)
  if (n.red < 2)
    fail(theme + ' SGR color red missing red=' + n.red)
  if (n.primary <= n.emph)
    fail(theme + ' page still looks uniformly bold/emphasized primary=' +
         n.primary + ' emph=' + n.emph)
  if (n.primary <= n.heading)
    fail(theme + ' headings still look like body/emphasis primary=' +
         n.primary + ' heading=' + n.heading)
  if (pal.heading.join(',') === pal.emph.join(',') ||
      pal.heading.join(',') === pal.primary.join(','))
    fail(theme + ' heading color not distinct from emphasis/primary')
  if (new Set([ pal.primary, pal.emph, pal.heading, pal.dim, pal.link, pal.red ].map(c => c.join(','))).size < 6)
    fail(theme + ' palette colors not distinct')
  // Style page vs linked PRINTF page render differs (link navigation landed).
  const clickStep = stepFor(out, /lines=7 line_count=7 /)
  const after = readPPM(Path.join(dir, 'steps', theme,
                                     'step-' + String(clickStep).padStart(2, '0') + '.ppm'))
  if (Buffer.compare(Buffer.from(im.data), Buffer.from(after.data)) === 0)
    fail(theme + ' inline link click did not change rendered page')
  console.log('  man style ' + theme + ' PPM palette/heading-blue assertions PASS')
}
NODE

if grep -E 'STYLE_BODY_MARKER|PRINTF_TARGET_MARKER|redalert|stylepage|/fake/man' \
   "$S135_DIR"/dark.out "$S135_DIR"/dark.err "$S135_DIR"/light.out \
   "$S135_DIR"/light.err "$S135_DIR"/svc.out "$S135_DIR"/svc.err \
   "$S135_DIR"/probe.out "$S135_DIR"/probe.err 2>/dev/null; then
  echo "test: man style leaked page/title/path text into logs" >&2
  exit 1
fi
if grep -Fq "$S135_TOKEN_VALUE" "$S135_DIR"/dark.out "$S135_DIR"/dark.err \
   "$S135_DIR"/light.out "$S135_DIR"/light.err "$S135_DIR"/svc.out \
   "$S135_DIR"/svc.err 2>/dev/null; then
  echo "test: man style leaked capability token" >&2
  exit 1
fi

cat >"$S135_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$S135_SOCK" --token-file "$S135_TOKEN" --role command \
  --session ses_man_style_quit <"$S135_DIR/quit.jsonl" \
  >"$S135_DIR/quit.out" 2>"$S135_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: man style service quit exit want 0 got $rc" >&2
  cat "$S135_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS native host styled man spans/colors/heading-blue dark/light PPM with link pointer geometry under Weston"
