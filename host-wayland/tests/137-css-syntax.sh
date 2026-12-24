#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 137. CSS syntax highlighting parity for the host syntax stack: native
# detection/mode, tree-sitter READY highlight classes/palettes dark+light,
# lexical fallback, timeout/budget degradation, windowed page/scroll stability,
# malformed/random safety and token non-leak.
CS_DIR="$TMP/css-syntax"
CS_RUNTIME="$CS_DIR/runtime"
CS_WORK="$CS_DIR/work"
CS_SVCWORK="$CS_DIR/svc-work"
CS_SOCK="$CS_RUNTIME/context.sock"
CS_TOKEN="$CS_RUNTIME/token"
CS_STEPS="$CS_DIR/steps"
mkdir -p "$CS_RUNTIME" "$CS_WORK" "$CS_SVCWORK" "$CS_STEPS"
chmod 700 "$CS_RUNTIME"

cat >"$CS_WORK/sample.css" <<'EOF'
/* Sample CSS fixture for native highlighting. */
@import url("theme.css");

:root {
  --accent-color: #268bd2;
  --gap-size: 8px;
}

body, .panel > h1[data-role="title"]:hover::before {
  margin: 0 1.5rem;
  color: #268bd2;
  background-color: rgba(0, 43, 54, 0.85);
  font-family: "Helvetica Neue", sans-serif;
  font-weight: bold !important;
}

@media (min-width: 640px) {
  .panel {
    display: grid;
    gap: var(--gap-size);
  }
}

@keyframes fade-in {
  from { opacity: 0; }
  to { opacity: 1; }
}
EOF
cp "$CS_WORK/sample.css" "$CS_WORK/SAMPLE.CSS"
cp "$CS_WORK/sample.css" "$CS_WORK/sample.scss"
cp "$CS_WORK/sample.css" "$CS_WORK/plain.txt"
cat >"$CS_WORK/broken.css" <<'EOF'
/* Unterminated broken CSS fixture.
.panel {
  color: #12;
  width: calc(100% - ;
  background: rgb(1, 2);
EOF
printf '/* bad \377\376\200 utf8 \303\050 */\n.panel { color: #268bd2; }\n' \
  >"$CS_WORK/invalid.css"
printf '.panel {\r\n  color: #268bd2;\r\n}\r\n' >"$CS_WORK/crlf.css"

node - "$CS_WORK" "$CS_SVCWORK" "$CS_DIR" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ work, svcWork, dir ] = process.argv.slice(2)
const sample = Fs.readFileSync(Path.join(work, 'sample.css'), 'utf8')

// Multi-screen CSS file for windowed page/scroll stability.
const winLines = [ '/* Multi-screen CSS fixture for windowed highlighting. */' ]
for (let i = 0; i < 130; i++) {
  const n = String(i).padStart(3, '0')
  winLines.push('.block-' + n + ' {')
  winLines.push('  color: #268bd2;')
  winLines.push('  margin: ' + (i % 9) + 'px 1.5rem;')
  winLines.push('  background: rgba(0, 43, 54, 0.85);')
  winLines.push('  font-weight: bold !important;')
  winLines.push('}')
  if (i % 12 === 0) winLines.push('/* block section ' + n + ' */')
}
Fs.writeFileSync(Path.join(work, 'window.css'), winLines.join('\n') + '\n')
Fs.writeFileSync(Path.join(svcWork, 'window.css'), winLines.join('\n') + '\n')

// Large CSS (<=256 KiB full-doc threshold) for timeout fallback equality.
let large = '/* large css fixture for timeout fallback */\n'
for (let i = 0; i < 1200; i++) {
  large += '.rule-' + i + ' { color: #268bd2; margin: ' + (i % 9) +
           'px 1.5rem; background: rgba(0, 43, 54, 0.85); font-weight: bold !important; }\n'
}
Fs.writeFileSync(Path.join(svcWork, 'large.css'), large)

const rngState = { x: 123456789 }
function rnd() {
  rngState.x = (1103515245 * rngState.x + 12345) & 0x7fffffff
  return rngState.x & 255
}
const random = Buffer.alloc(512)
for (let i = 0; i < random.length; i++) random[i] = rnd()
Fs.writeFileSync(Path.join(work, 'random.css'), random)
Fs.writeFileSync(Path.join(work, 'longline.css'), 'x'.repeat(100000))
Fs.writeFileSync(Path.join(work, 'wide.css'), 'a'.repeat(1200))
Fs.writeFileSync(Path.join(work, 'overflow.css'),
  '.rule { margin: ' + '0 '.repeat(180) + '0; }\n')
Fs.writeFileSync(Path.join(svcWork, 'sample.css'), sample)
NODE

run_core() {
  name=$1
  file=$2
  theme=$3
  shift 3
  out="$CS_DIR/${name}-${theme}.out"
  err="$CS_DIR/${name}-${theme}.err"
  ppm="$CS_DIR/${name}-${theme}.ppm"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --theme "$theme" --exit-after-ready \
    --width 800 --height 400 "$@" --ppm "$ppm" "$CS_WORK/$file" \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: CSS core $name/$theme host exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=frame_wait_timeout' "$out"; then
    echo "test: CSS core $name/$theme frame wait timeout" >&2
    exit 1
  fi
  grep -q '^info host_syntax ' "$out" || {
    echo "test: CSS core $name/$theme missing host_syntax log" >&2
    cat "$out" >&2 || true
    exit 1
  }
}

for theme in dark light; do
  run_core css sample.css "$theme"
  run_core cssupper SAMPLE.CSS "$theme"
  run_core csslex sample.css "$theme" --lexical-syntax
  run_core cssplain plain.txt "$theme" --no-syntax
  run_core cssnosyntax sample.css "$theme" --no-syntax
  run_core cssscss sample.scss "$theme"
done
run_core cssbroken broken.css dark
run_core cssbroken broken.css light
run_core csscrlf crlf.css dark
for spec in invalid:invalid.css random:random.css longline:longline.css \
            wide:wide.css overflow:overflow.css; do
  key=${spec%%:*}
  file=${spec#*:}
  run_core "$key" "$file" dark
done

"$GO_WRAPPER" --service socket --runtime-dir "$CS_RUNTIME" \
  --work "$CS_SVCWORK" --context-id ctx-host-css-syntax --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$CS_DIR/svc.out" 2>"$CS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CS_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: CSS socket service exited early" >&2
    cat "$CS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CS_SOCK" ] || {
  echo "test: CSS socket service did not appear" >&2
  cat "$CS_DIR/svc.err" >&2 || true
  exit 1
}
CS_TOKEN_VALUE=$(cat "$CS_TOKEN")

run_service() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$CS_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$CS_SOCK" --token-file "$CS_TOKEN" \
    --role edit --work "$CS_SVCWORK" --exit-after-ready \
    --width 800 --height 400 "$@" --script "$script" \
    --ppm-step-dir "$CS_STEPS/$name" --ppm "$CS_DIR/$name.ppm" \
    >"$CS_DIR/$name.out" 2>"$CS_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: CSS service $name host exited $rc" >&2
    cat "$CS_DIR/$name.out" "$CS_DIR/$name.err" >&2 || true
    tail -20 "$CS_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CS_DIR/$name.err" || {
    echo "test: CSS service $name missing ready stage" >&2
    cat "$CS_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$CS_DIR/$name.out"; then
    echo "test: CSS service $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$CS_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$CS_DIR/$name.out"; then
    echo "test: CSS service $name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$CS_DIR/$name.out" >&2 || true
    exit 1
  fi
}

cat >"$CS_DIR/window.txt" <<'EOF'
open-file window.css 1 1
syntax-wait
key C-v
scroll 20
scroll 1
scroll 1
key C-v
scroll 3
key A-v
key A-v
scroll -1
scroll -1
scroll -3
scroll -20
EOF
run_service window "$CS_DIR/window.txt" --windowed-view

cat >"$CS_DIR/legacy.txt" <<'EOF'
open-file sample.css 1 1
syntax-wait
command run syntax status
open-file window.css 1 1
scroll 4
syntax-wait
EOF
run_service legacy "$CS_DIR/legacy.txt"

cat >"$CS_DIR/timeout.txt" <<'EOF'
open-file large.css 1 1
syntax-wait
command run syntax status
EOF
run_service timeout "$CS_DIR/timeout.txt" --syntax-timeout-ms 1
run_service lexical "$CS_DIR/timeout.txt" --lexical-syntax

CS_DIR="$CS_DIR" CS_STEPS="$CS_STEPS" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.CS_DIR
const stepsDir = process.env.CS_STEPS
function fail(msg) { console.error('test: CSS syntax ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  const data = buf.subarray(pos)
  if (data.length !== w * h * 3) fail('PPM payload size ' + file)
  return { w, h, data, bytes: buf }
}
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
function bodyBytes(im) {
  const out = []
  // Skip the 127 per-pane modeline row (content_top 19 + row 19); its
  // mode/file label legitimately differs across plain/scss/CSS fixtures.
  for (let y = 38; y < im.h; y++) {
    const off = y * im.w * 3
    for (let x = 0; x < im.w * 3; x++) out.push(im.data[off + x])
  }
  return Buffer.from(out)
}
function lineLog(file, kind) {
  const txt = Fs.readFileSync(file, 'utf8')
  const re = new RegExp('^info ' + kind + ' (.*)$', 'm')
  const m = txt.match(re)
  if (!m) fail('missing ' + kind + ' in ' + Path.basename(file))
  const f = {}
  for (const part of m[1].split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
const tsColors = {
  dark: {
    comment: [216, 77, 142], keyword: [42, 161, 152],
    string: [133, 153, 0], number: [125, 129, 200], type: [38, 139, 210],
    fn: [209, 96, 47], constant: [181, 137, 0], variable: [131, 148, 150],
    op: [192, 192, 192], error: [224, 74, 69],
  },
  light: {
    comment: [101, 123, 131], keyword: [27, 110, 163],
    string: [93, 120, 16], number: [127, 109, 16], type: [29, 126, 123],
    fn: [203, 75, 22], constant: [211, 54, 130], variable: [7, 54, 66],
    op: [66, 95, 104], error: [220, 50, 47],
  },
}
const lexColors = {
  comment: [211, 54, 130], keyword: [42, 161, 152], string: [133, 153, 0],
  number: [108, 113, 196], type: [38, 139, 210], fn: [203, 75, 22],
  constant: [181, 137, 0], preproc: [131, 148, 150],
}
for (const theme of [ 'dark', 'light' ]) {
  for (const key of [ 'css', 'cssupper' ]) {
    const base = Path.join(dir, key + '-' + theme)
    const log = lineLog(base + '.out', 'host_syntax')
    if (log.lang !== 'css') fail(key + '/' + theme + ' lang ' + log.lang)
    if (log.state !== 'ok') fail(key + '/' + theme + ' state ' + log.state)
    if (log.engine !== 'tree-sitter' || log.parser !== 'tree-sitter' ||
        log.status !== 'ready' || log.fallback !== '0' ||
        log.legacy_engine !== 'syntax' || log.root_error !== '0')
      fail(key + '/' + theme + ' expected tree-sitter ready: ' + JSON.stringify(log))
    if (Number(log.spans) < 80) fail(key + '/' + theme + ' spans ' + log.spans)
    const im = readPPM(base + '.ppm')
    if (im.w !== 800 || im.h !== 400) fail(key + '/' + theme + ' bad PPM shape')
    const required = [ 'comment', 'keyword', 'string', 'number', 'type',
                       'fn', 'constant', 'variable', 'op' ]
    const found = new Set()
    for (const name of required) {
      const c = tsColors[theme][name]
      if (count(im, c, 0, 20, im.w, im.h) <= 0)
        fail(key + '/' + theme + ' missing ' + name + ' color ' + c)
      found.add(name)
    }
    if (found.size < 9) fail(key + '/' + theme + ' distinct classes ' + found.size)
    const bg = theme === 'dark' ? [0, 43, 54] : [253, 246, 227]
    if (count(im, bg, 0, 20, im.w, im.h) < 1000)
      fail(key + '/' + theme + ' background missing')
    const modeline = Fs.readFileSync(base + '.out', 'utf8')
      .match(/^info host_modeline .* mode_key=css mode_name=CSS lang=css icon=css icon_kind=badge .*$/m)
    if (!modeline) fail(key + '/' + theme + ' CSS modeline/icon missing')
  }
  // Lexical baseline CSS: distinct palette classes + differs from plain.
  const lexBase = Path.join(dir, 'csslex-' + theme)
  const lexLog = lineLog(lexBase + '.out', 'host_syntax')
  if (lexLog.lang !== 'css' || lexLog.engine !== 'lexical' ||
      lexLog.parser !== 'lexical' || lexLog.status !== 'fallback' ||
      lexLog.fallback !== '1' || lexLog.legacy_engine !== 'fallback')
    fail('csslex/' + theme + ' wrong lexical log: ' + JSON.stringify(lexLog))
  if (Number(lexLog.spans) < 60) fail('csslex/' + theme + ' spans ' + lexLog.spans)
  const lexIm = readPPM(lexBase + '.ppm')
  for (const name of [ 'comment', 'keyword', 'string', 'number', 'type',
                       'fn', 'constant', 'preproc' ]) {
    const c = lexColors[name]
    if (count(lexIm, c, 0, 20, lexIm.w, lexIm.h) <= 0)
      fail('csslex/' + theme + ' missing ' + name + ' color ' + c)
  }
  const plainIm = readPPM(Path.join(dir, 'cssplain-' + theme + '.ppm'))
  const nosynIm = readPPM(Path.join(dir, 'cssnosyntax-' + theme + '.ppm'))
  const tsIm = readPPM(Path.join(dir, 'css-' + theme + '.ppm'))
  if (Buffer.compare(bodyBytes(plainIm), bodyBytes(nosynIm)) !== 0)
    fail('plain/no-syntax CSS pixels differ for ' + theme)
  if (Buffer.compare(bodyBytes(tsIm), bodyBytes(nosynIm)) === 0)
    fail('tree-sitter CSS pixels identical to --no-syntax for ' + theme)
  if (Buffer.compare(bodyBytes(lexIm), bodyBytes(nosynIm)) === 0)
    fail('lexical CSS pixels identical to --no-syntax for ' + theme)
  if (Buffer.compare(bodyBytes(tsIm), bodyBytes(lexIm)) === 0)
    fail('tree-sitter/lexical CSS pixels identical for ' + theme)
  // SCSS remains plain/unsupported (no CSS treesitter/lexical spans).
  const scssLog = lineLog(Path.join(dir, 'cssscss-' + theme + '.out'), 'host_syntax')
  if (scssLog.lang !== 'plain' || scssLog.state !== 'unsupported' ||
      Number(scssLog.spans) !== 0 || scssLog.engine !== 'plain' ||
      scssLog.parser !== 'plain')
    fail('scss/' + theme + ' expected plain unsupported: ' + JSON.stringify(scssLog))
  const scssIm = readPPM(Path.join(dir, 'cssscss-' + theme + '.ppm'))
  if (Buffer.compare(bodyBytes(scssIm), bodyBytes(plainIm)) !== 0)
    fail('scss/' + theme + ' body pixels differ from plain text')
}
for (const theme of [ 'dark', 'light' ]) {
  const base = Path.join(dir, 'cssbroken-' + theme)
  const log = lineLog(base + '.out', 'host_syntax')
  if (log.lang !== 'css' || log.engine !== 'tree-sitter' ||
      log.status !== 'ready' || log.root_error !== '1')
    fail('cssbroken/' + theme + ' expected recovered root_error=1: ' + JSON.stringify(log))
  if (Number(log.spans) <= 0) fail('cssbroken/' + theme + ' zero spans')
  const im = readPPM(base + '.ppm')
  const ec = tsColors[theme].error
  if (count(im, ec, 0, 20, im.w, im.h) <= 0)
    fail('cssbroken/' + theme + ' missing error color ' + ec)
  const nosyn = readPPM(Path.join(dir, 'cssnosyntax-' + theme + '.ppm'))
  if (Buffer.compare(bodyBytes(im), bodyBytes(nosyn)) === 0)
    fail('cssbroken/' + theme + ' pixels identical to --no-syntax')
  const modeline = Fs.readFileSync(base + '.out', 'utf8')
    .match(/^info host_modeline .* mode_key=css mode_name=CSS lang=css icon=css /m)
  if (!modeline) fail('cssbroken/' + theme + ' CSS modeline missing')
}
{
  const crlfLog = lineLog(Path.join(dir, 'csscrlf-dark.out'), 'host_syntax')
  if (crlfLog.lang !== 'css' || crlfLog.state !== 'ok' ||
      crlfLog.engine !== 'tree-sitter' || crlfLog.status !== 'ready')
    fail('crlf CSS log wrong: ' + JSON.stringify(crlfLog))
}
const degraded = [
  [ 'invalid-dark', { state: 'invalid', spans: 0 } ],
  [ 'random-dark', { states: [ 'invalid', 'budget', 'overflow' ] } ],
  [ 'longline-dark', { state: 'budget', spans: 0 } ],
  [ 'wide-dark', { state: 'budget', spans: 0 } ],
  [ 'overflow-dark', { state: 'overflow', spans: 0 } ],
]
for (const [ name, exp ] of degraded) {
  const log = lineLog(Path.join(dir, name + '.out'), 'host_syntax')
  if (exp.states) {
    if (!exp.states.includes(log.state)) fail(name + ' state ' + log.state)
  } else if (log.state !== exp.state) fail(name + ' state ' + log.state + ' != ' + exp.state)
  if (exp.spans !== undefined && Number(log.spans) !== exp.spans)
    fail(name + ' spans ' + log.spans + ' != ' + exp.spans)
  const im = readPPM(Path.join(dir, name + '.ppm'))
  if (im.w !== 800 || im.h !== 400) fail(name + ' bad PPM shape')
}
// Windowed service CSS: tree-sitter window requests (full_doc=0), ready
// highlight logs, scroll/page stability and top-of-file PPM equality.
{
  const out = Fs.readFileSync(Path.join(dir, 'window.out'), 'utf8')
  const lines = out.split('\n')
  const reqs = lines.filter(l => l.startsWith('info host_syntax_req ') &&
    / lang=css /.test(l))
  check(reqs.length > 0, 'windowed CSS missing host_syntax_req lang=css')
  check(reqs.every(l => / full_doc=0$/.test(l)),
    'windowed CSS used full_doc=1: ' + JSON.stringify(reqs.filter(l => !/ full_doc=0$/.test(l))))
  const ready = lines.filter(l => l.startsWith('info host_syntax ') &&
    / lang=css /.test(l) && / engine=tree-sitter parser=tree-sitter /.test(l) &&
    / status=ready /.test(l))
  check(ready.length > 0, 'windowed CSS missing ready tree-sitter host_syntax')
  const modeline = out.match(/^info host_modeline .* mode_key=css mode_name=CSS lang=css icon=css /m)
  check(!!modeline, 'service CSS modeline/icon missing')
  const scriptLines = Fs.readFileSync(Path.join(dir, 'window.txt'), 'utf8')
    .split('\n').map(l => l.trim()).filter(Boolean)
  const stepLogs = lines.filter(l => l.startsWith('info script_step '))
  check(stepLogs.length === scriptLines.length,
    'window script_step count ' + stepLogs.length + ' != ' + scriptLines.length)
  const stepDir = Path.join(stepsDir, 'window')
  const stepFiles = Fs.readdirSync(stepDir).filter(f => /^step-\d+\.ppm$/.test(f)).sort()
  check(stepFiles.length === scriptLines.length,
    'window step PPM count ' + stepFiles.length + ' != ' + scriptLines.length)
  const errorRGB = [ 224, 74, 69 ]
  for (const f of stepFiles) {
    const im = readPPM(Path.join(stepDir, f))
    if (im.w !== 800 || im.h !== 400) fail('window ' + f + ' bad shape')
    const red = count(im, errorRGB, 0, 20, im.w, im.h)
    check(red === 0, 'window valid CSS step ' + f + ' had ' + red + ' error pixels')
  }
  // Step 1 is the initial open before the async worker returns; step 2 is the
  // stable top-of-file frame after syntax-wait. Returning to the top after
  // paging/scrolling must reproduce that stable frame byte-for-byte.
  check(stepFiles.length >= 3, 'window too few step PPMs')
  const topStable = readPPM(Path.join(stepDir, stepFiles[1]))
  const last = readPPM(Path.join(stepDir, stepFiles[stepFiles.length - 1]))
  check(Buffer.compare(bodyBytes(topStable), bodyBytes(last)) === 0,
    'window top-of-file PPM differs after scroll return')
  const final = readPPM(Path.join(dir, 'window.ppm'))
  check(Buffer.compare(bodyBytes(topStable), bodyBytes(final)) === 0,
    'window final PPM differs from top-of-file')
}
// Legacy service CSS status + timeout fallback PPM equals lexical baseline.
{
  const out = Fs.readFileSync(Path.join(dir, 'legacy.out'), 'utf8')
  check(/^info host_syntax lang=css .*engine=tree-sitter parser=tree-sitter .*legacy_engine=syntax status=ready /m.test(out),
    'legacy CSS missing ready tree-sitter log')
  check(/^info host_syntax_status enabled=1 flag=default lang=css /m.test(out),
    'legacy CSS syntax status lang/flag wrong')
  const tOut = Fs.readFileSync(Path.join(dir, 'timeout.out'), 'utf8')
  check(/^info host_syntax_status .* lang=css .* status=fallback reason=parse_timeout /m.test(tOut),
    'timeout CSS status missing parse_timeout fallback')
  const tLog = tOut.match(/^info host_syntax lang=css .* status=fallback reason=parse_timeout /m)
  check(!!tLog, 'timeout CSS host_syntax parse_timeout fallback missing')
  const tPpm = readPPM(Path.join(dir, 'timeout.ppm'))
  const lPpm = readPPM(Path.join(dir, 'lexical.ppm'))
  check(Buffer.compare(tPpm.bytes, lPpm.bytes) === 0,
    'timeout CSS fallback PPM differs from lexical baseline')
  const lOut = Fs.readFileSync(Path.join(dir, 'lexical.out'), 'utf8')
  check(/^info host_syntax lang=css .*engine=lexical parser=lexical legacy_engine=fallback status=fallback reason=lexical_baseline /m.test(lOut),
    'lexical baseline CSS log wrong')
}
console.log('  css syntax detection/mode/ready/lexical/budget/window/PPM assertions PASS')
NODE

if grep -Fq "$CS_TOKEN_VALUE" "$CS_DIR"/*.out "$CS_DIR"/*.err \
   "$CS_DIR"/svc.* "$CS_WORK"/* "$CS_SVCWORK"/* 2>/dev/null; then
  echo "test: CSS syntax capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: CSS syntax context died after host detach" >&2
  exit 1
}
cat >"$CS_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CS_SOCK" --token-file "$CS_TOKEN" --role command \
  --session ses_css_syntax_quit <"$CS_DIR/quit.jsonl" \
  >"$CS_DIR/quit.out" 2>"$CS_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: CSS syntax service quit exit want 0 got $rc" >&2
  cat "$CS_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS CSS detection/tree-sitter/lexical/timeout/window/palette/mode/token under Weston"
