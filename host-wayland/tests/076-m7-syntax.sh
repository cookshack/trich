#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T13 host token-span renderer + bounded lexical syntax fallback: core
# Go/JS/JSON/Python/C/diff/shell/Markdown fixtures in dark+light with distinct
# token colors, multi-line comment state, degraded/broken/invalid/random/100KB
# line/wide/overflow plain-degrade, --no-syntax/plain PPM equality, service
# theme-switch cache-hit recolor, edit dirty invalidation + save/cursor,
# Code diff row colors + metadata, syntax status command, token non-leak.
M7T13_DIR="$TMP/m7t13"
M7T13_RUNTIME="$M7T13_DIR/runtime"
M7T13_WORK="$M7T13_DIR/work"
M7T13_SOCK="$M7T13_RUNTIME/context.sock"
M7T13_TOKEN="$M7T13_RUNTIME/token"
M7T13_STEPS="$M7T13_DIR/steps"
M7T13_FIXTURE="$SCRIPT_DIR/m6-row.events.jsonl"
mkdir -p "$M7T13_RUNTIME" "$M7T13_WORK" "$M7T13_STEPS"
chmod 700 "$M7T13_RUNTIME"

cat >"$M7T13_WORK/sample.go" <<'EOF'
// comment line
package main

import "fmt"

/* block comment
still comment */
func add(a int, b int) int {
	return a + b*2
}
func main() {
	msg := "hello world"
	fmt.Println(msg, true, 42)
}
EOF
cat >"$M7T13_WORK/sample.js" <<'EOF'
// js comment
const MAX_ITEMS = 32;
class Box {}
const answer = 42;
function greet(name) {
  /* block
     comment */
  const s = `template ${name}`;
  return /ab+c/i.test(s) ? "yes" : null;
}
EOF
cat >"$M7T13_WORK/sample.json" <<'EOF'
{
  "name": "trich",
  "count": 42,
  "ok": true,
  "none": null
}
EOF
cat >"$M7T13_WORK/sample.py" <<'EOF'
# py comment
class Parser:
    def run(self, count: int) -> str:
        """doc string
        second line"""
        return "value" + str(count + 3)
EOF
cat >"$M7T13_WORK/sample.c" <<'EOF'
#include <stdio.h>
/* c block
   comment */
static int add(int a, int b) {
    return a + b * 3;
}
int main(void) { printf("hi %d", NULL); return 0; }
EOF
cat >"$M7T13_WORK/sample.diff" <<'EOF'
diff --git a/x.go b/x.go
--- a/x.go
+++ b/x.go
@@ -1,2 +1,2 @@
 package main
-old := 1
+new := 2
 context
EOF
cat >"$M7T13_WORK/sample.sh" <<'EOF'
#!/bin/sh
# shell comment
name="world"
if [ "$name" = "world" ]; then
  echo "hello" $name 42
fi
EOF
cat >"$M7T13_WORK/sample.md" <<'EOF'
# Heading
- list item
> quote
`code`
EOF
cat >"$M7T13_WORK/note.go" <<'EOF'
/*
comment line
*/
func foo() int {
	return 7
}
EOF
cat >"$M7T13_WORK/broken.js" <<'EOF'
/* closed */ const s = "unterminated
function ( { [ ]
const t = `template
EOF
cat >"$M7T13_WORK/unterminated.go" <<'EOF'
package main
/*
never closed comment
func main() {
EOF
printf '\001\002\177\377\376\200ABC\n' >"$M7T13_WORK/invalid.go"
printf 'package main\n\000\001\377binary\n' >"$M7T13_WORK/nul.go"
node - "$M7T13_WORK/random.go" "$M7T13_WORK/longline.go" "$M7T13_WORK/wide.go" "$M7T13_WORK/overflow.go" <<'NODE'
const fs = require('fs')
const b = Buffer.alloc(512)
for (let i = 0; i < b.length; i++)
  b[i] = (i * 73 + 17) & 255
fs.writeFileSync(process.argv[2], b)
fs.writeFileSync(process.argv[3], 'x'.repeat(100000))
fs.writeFileSync(process.argv[4], 'a'.repeat(1200))
fs.writeFileSync(process.argv[5], 'var x = ' + 'a+'.repeat(150) + 'a\n')
NODE
cp "$M7T13_WORK/sample.go" "$M7T13_WORK/plain.txt"

run_m7t13_core() {
  name=$1
  file=$2
  theme=$3
  shift 3
  out="$M7T13_DIR/${name}-${theme}.out"
  err="$M7T13_DIR/${name}-${theme}.err"
  ppm="$M7T13_DIR/${name}-${theme}.ppm"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --theme "$theme" --exit-after-ready \
    --width 800 --height 400 "$@" --ppm "$ppm" "$M7T13_WORK/$file" \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: M7-T13 core $name/$theme host exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=frame_wait_timeout' "$out"; then
    echo "test: M7-T13 core $name/$theme frame wait timeout" >&2
    exit 1
  fi
  if ! grep -q '^info host_syntax ' "$out"; then
    echo "test: M7-T13 core $name/$theme missing host_syntax log" >&2
    cat "$out" >&2 || true
    exit 1
  fi
}

for spec in go:sample.go js:sample.js json:sample.json py:sample.py \
            c:sample.c diff:sample.diff sh:sample.sh md:sample.md \
            note:note.go; do
  key=${spec%%:*}
  file=${spec#*:}
  for theme in dark light; do
    run_m7t13_core "$key" "$file" "$theme"
  done
done
run_m7t13_core plain plain.txt dark
run_m7t13_core plain plain.txt light
run_m7t13_core nosyntax sample.go dark --no-syntax
run_m7t13_core nosyntax sample.go light --no-syntax

if ! grep -q '^info host_syntax lang=plain cache=none spans=0 .*state=unsupported ' "$M7T13_DIR/plain-dark.out" ||
   ! grep -q '^info host_syntax lang=go cache=none spans=0 .*state=disabled ' "$M7T13_DIR/nosyntax-dark.out"; then
  echo "test: M7-T13 plain/no-syntax host_syntax state logs missing" >&2
  cat "$M7T13_DIR/plain-dark.out" "$M7T13_DIR/nosyntax-dark.out" >&2 || true
  exit 1
fi

for spec in broken:broken.js unterminated:unterminated.go \
            invalid:invalid.go nul:nul.go random:random.go \
            longline:longline.go wide:wide.go overflow:overflow.go; do
  key=${spec%%:*}
  file=${spec#*:}
  run_m7t13_core "$key" "$file" dark
done

# Service mode: Code diff rows, syntax status, theme cache-hit recolor, edit
# dirty invalidation, save/cursor, cached tokens recolored dark/light.
"$GO_WRAPPER" --service socket --runtime-dir "$M7T13_RUNTIME" \
  --work "$M7T13_WORK" --context-id ctx-host-m7t13 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T13_FIXTURE" \
  >"$M7T13_DIR/svc.out" 2>"$M7T13_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T13_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T13 socket service exited early" >&2
    cat "$M7T13_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T13_SOCK" ] || {
  echo "test: M7-T13 context socket did not appear" >&2
  cat "$M7T13_DIR/svc.err" >&2 || true
  exit 1
}
M7T13_TOKEN_VALUE=$(cat "$M7T13_TOKEN")
cat >"$M7T13_DIR/prep-close-dir.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"tab","action":"close"}}
EOF
node "$AGENT_CLI" --socket "$M7T13_SOCK" --token-file "$M7T13_TOKEN" --role command \
  --session ses_m7t13_prep_close <"$M7T13_DIR/prep-close-dir.jsonl" \
  >"$M7T13_DIR/prep-close-dir.out" 2>"$M7T13_DIR/prep-close-dir.err"
grep -q '"ok":true' "$M7T13_DIR/prep-close-dir.out" || {
  echo "test: M7-T13 prep close startup Dir tab failed" >&2
  cat "$M7T13_DIR/prep-close-dir.out" "$M7T13_DIR/prep-close-dir.err" >&2 || true
  exit 1
}

run_m7t13_service() {
  name=$1
  shift
  out="$M7T13_DIR/${name}.out"
  err="$M7T13_DIR/${name}.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 35 "$BIN" --socket "$M7T13_SOCK" --token-file "$M7T13_TOKEN" \
    --role edit --exit-after-ready --width 800 --height 400 "$@" \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: M7-T13 service $name host exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  if ! grep -q '^stage ready ' "$err"; then
    echo "test: M7-T13 service $name missing ready stage" >&2
    cat "$err" >&2 || true
    exit 1
  fi
  if grep -q 'response_ok=0' "$out"; then
    echo "test: M7-T13 service $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
}

run_m7t13_service code-dark --ppm "$M7T13_DIR/code-dark.ppm"
run_m7t13_service code-light --theme light --ppm "$M7T13_DIR/code-light.ppm"
cat >"$M7T13_DIR/code-rows.txt" <<'EOF'
focus ses_main
code-row move 1
code-row move 1
code-row move 1
EOF
run_m7t13_service code-rows --script "$M7T13_DIR/code-rows.txt" \
  --ppm "$M7T13_DIR/code-rows.ppm"

cat >"$M7T13_DIR/script.txt" <<'EOF'
open-file sample.go 4 1
command run syntax status
theme toggle
theme dark
open-file note.go 1 1
open-file note.go 2 1
text */
save
command run syntax status
EOF
run_m7t13_service script --script "$M7T13_DIR/script.txt" \
  --ppm-step-dir "$M7T13_STEPS" --ppm "$M7T13_DIR/script.ppm"

printf '/*\n*/comment line\n*/\nfunc foo() int {\n\treturn 7\n}\n' \
  >"$M7T13_DIR/expected-note.go"
if ! cmp -s "$M7T13_WORK/note.go" "$M7T13_DIR/expected-note.go"; then
  echo "test: M7-T13 edited note.go bytes differ from expected" >&2
  od -An -tc "$M7T13_WORK/note.go" >&2 || true
  exit 1
fi
grep -q '^info script_step index=6 .*cursor_col=0 cursor_line=1$' "$M7T13_DIR/script.out" || {
  echo "test: M7-T13 open-file note.go cursor/point log missing" >&2
  grep 'script_step' "$M7T13_DIR/script.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=7 .*cursor_col=2 cursor_line=1$' "$M7T13_DIR/script.out" || {
  echo "test: M7-T13 edited cursor/point log missing" >&2
  grep 'script_step' "$M7T13_DIR/script.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=8 .*cursor_col=2 cursor_line=1$' "$M7T13_DIR/script.out" || {
  echo "test: M7-T13 saved cursor/point log missing" >&2
  grep 'script_step' "$M7T13_DIR/script.out" >&2 || true
  exit 1
}

M7T13_DIR="$M7T13_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M7T13_DIR
function fail(msg) { console.error('test: M7-T13 ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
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
  return { w, h, data }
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
function lineLog(file) {
  const txt = fs.readFileSync(file, 'utf8')
  const m = txt.match(/^info host_syntax (.*)$/m)
  if (!m) fail('missing host_syntax in ' + path.basename(file))
  const f = {}
  for (const part of m[1].split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
const colors = {
  comment: [211, 54, 130], keyword: [42, 161, 152], string: [133, 153, 0],
  number: [108, 113, 196], type: [38, 139, 210], fn: [203, 75, 22],
  constant: [181, 137, 0], preprocDark: [131, 148, 150],
  preprocLight: [101, 123, 131], diffAdd: [133, 153, 0],
  diffDel: [220, 50, 47], diffHeader: [181, 137, 0],
  diffHunk: [38, 139, 210],
}
/* M7-T18 tree-sitter Solarized 14-class palette (host_bridge/trich_host_palette). */
const tsColors = {
  dark: {
    comment: [216, 77, 142], keyword: [42, 161, 152],
    string: [133, 153, 0], number: [125, 129, 200], type: [38, 139, 210],
    fn: [209, 96, 47], constant: [181, 137, 0],
    preproc: [176, 123, 208], op: [192, 192, 192], error: [224, 74, 69],
  },
  light: {
    comment: [101, 123, 131], keyword: [27, 110, 163],
    string: [93, 120, 16], number: [127, 109, 16], type: [29, 126, 123],
    fn: [203, 75, 22], constant: [211, 54, 130],
    preproc: [137, 50, 103], op: [66, 95, 104], error: [220, 50, 47],
  },
}
const tsKeys = new Set([ 'go', 'json', 'c', 'js', 'py', 'note' ])
const coreExpect = {
  go: { lang: 'go', required: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn', 'constant' ], distinct: 6 },
  js: { lang: 'js', required: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn', 'constant' ], distinct: 6 },
  json: { lang: 'json', required: [ 'string', 'number', 'constant' ], distinct: 3 },
  py: { lang: 'python', required: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn' ], distinct: 6 },
  c: { lang: 'c', required: [ 'comment', 'keyword', 'string', 'number', 'fn', 'constant', 'preproc' ], distinct: 6 },
  diff: { lang: 'diff', required: [ 'diffAdd', 'diffDel', 'diffHeader', 'diffHunk' ], distinct: 4 },
  sh: { lang: 'shell', required: [ 'comment', 'keyword', 'string', 'number', 'fn' ], distinct: 4 },
  md: { lang: 'markdown', required: [ 'keyword', 'comment', 'string' ], distinct: 3 },
  note: { lang: 'go', required: [ 'comment', 'keyword', 'fn', 'number', 'type' ], distinct: 4 },
}
for (const [ key, exp ] of Object.entries(coreExpect)) {
  for (const theme of [ 'dark', 'light' ]) {
    const base = path.join(dir, key + '-' + theme)
    const log = lineLog(base + '.out')
    if (log.lang !== exp.lang)
      fail(key + '/' + theme + ' lang ' + log.lang + ' != ' + exp.lang)
    if (log.state !== 'ok')
      fail(key + '/' + theme + ' state ' + log.state + ' != ok')
    if (Number(log.spans) <= 0)
      fail(key + '/' + theme + ' zero spans')
    if (log.cache !== 'miss')
      fail(key + '/' + theme + ' first pass cache ' + log.cache + ' != miss')
    if (tsKeys.has(key)) {
      if (log.engine !== 'tree-sitter' || log.parser !== 'tree-sitter' ||
          log.status !== 'ready' || log.fallback !== '0' ||
          log.legacy_engine !== 'syntax')
        fail(key + '/' + theme + ' expected tree-sitter ready: ' + JSON.stringify(log))
    }
    else if (log.engine !== 'lexical' || log.parser !== 'lexical' ||
             log.status !== 'fallback' || log.fallback !== '1' ||
             log.legacy_engine !== 'fallback')
      fail(key + '/' + theme + ' expected lexical fallback: ' + JSON.stringify(log))
    const im = readPPM(base + '.ppm')
    if (im.w !== 800 || im.h !== 400) fail(key + '/' + theme + ' bad PPM shape')
    const found = new Set()
    for (const name of exp.required) {
      if (name === 'preproc') {
        const pc = tsKeys.has(key) ? tsColors[theme].preproc
                                   : (theme === 'dark' ? colors.preprocDark
                                                       : colors.preprocLight)
        if (count(im, pc, 0, 0, im.w, im.h - 20) <= 0)
          fail(key + '/' + theme + ' missing preprocessor color')
        found.add('preproc')
        continue
      }
      const c = tsKeys.has(key) ? tsColors[theme][name] : colors[name]
      if (!c) continue
      if (count(im, c, 0, 0, im.w, im.h - 20) <= 0)
        fail(key + '/' + theme + ' missing ' + name + ' color ' + c)
      found.add(name)
    }
    if (found.size < exp.distinct)
      fail(key + '/' + theme + ' distinct colors ' + found.size + ' < ' + exp.distinct)
    const bg = theme === 'dark' ? [ 0, 43, 54 ] : [ 253, 246, 227 ]
    if (count(im, bg, 0, 0, im.w, im.h - 20) < 1000)
      fail(key + '/' + theme + ' background fill missing')
  }
}
{
  const im = readPPM(path.join(dir, 'note-dark.ppm'))
  // 127 per-pane modelines reserve the top content row (content_top 19 +
  // one modeline row 19) before buffer text begins.
  const top = 38, lineH = 19
  if (count(im, tsColors.dark.comment, 0, top, im.w, top + 3 * lineH) < 30)
    fail('note multi-line comment rows missing comment color')
  if (count(im, tsColors.dark.keyword, 0, top + lineH, im.w, top + 2 * lineH) !== 0)
    fail('note continuation comment row has keyword color')
  if (count(im, tsColors.dark.keyword, 0, top + 3 * lineH, im.w, top + 4 * lineH) === 0)
    fail('note func row missing keyword color')
  if (count(im, tsColors.dark.fn, 0, top + 3 * lineH, im.w, top + 4 * lineH) === 0)
    fail('note func row missing function color')
}
{
  const p = lineLog(path.join(dir, 'plain-dark.out'))
  if (p.lang !== 'plain' || p.state !== 'unsupported' || Number(p.spans) !== 0)
    fail('plain unsupported log wrong: ' + JSON.stringify(p))
  for (const theme of [ 'dark', 'light' ]) {
    const ns = lineLog(path.join(dir, 'nosyntax-' + theme + '.out'))
    if (ns.state !== 'disabled' || Number(ns.spans) !== 0 || ns.cache !== 'none')
      fail('no-syntax log wrong for ' + theme + ': ' + JSON.stringify(ns))
    const plain = readPPM(path.join(dir, 'plain-' + theme + '.ppm'))
    const noSyntax = readPPM(path.join(dir, 'nosyntax-' + theme + '.ppm'))
    const go = readPPM(path.join(dir, 'go-' + theme + '.ppm'))
    function bufferBytes(im) {
      const out = []
      // Skip the 127 per-pane modeline row (content_top 19 + row 19); its
      // mode/file label legitimately differs between plain and sample.go.
      for (let y = 38; y < im.h; y++) {
        const off = y * im.w * 3
        for (let x = 0; x < im.w * 3; x++) out.push(im.data[off + x])
      }
      return Buffer.from(out)
    }
    if (Buffer.compare(bufferBytes(plain), bufferBytes(noSyntax)) !== 0)
      fail('--no-syntax buffer pixels differ from unknown/plain text for ' + theme)
    if (Buffer.compare(bufferBytes(go), bufferBytes(noSyntax)) === 0)
      fail('syntax-enabled Go buffer pixels identical to --no-syntax for ' + theme)
  }
}
const degraded = [
  [ 'broken-dark', { state: 'ok' } ],
  [ 'unterminated-dark', { state: 'ok' } ],
  [ 'invalid-dark', { state: 'invalid', spans: 0 } ],
  [ 'random-dark', { states: [ 'invalid', 'budget', 'overflow' ] } ],
  [ 'longline-dark', { state: 'budget', spans: 0 } ],
  [ 'wide-dark', { state: 'budget', spans: 0 } ],
  [ 'overflow-dark', { state: 'overflow', spans: 0 } ],
]
for (const [ name, exp ] of degraded) {
  const log = lineLog(path.join(dir, name + '.out'))
  if (exp.states) {
    if (!exp.states.includes(log.state)) fail(name + ' state ' + log.state)
  }
  else if (log.state !== exp.state)
    fail(name + ' state ' + log.state + ' != ' + exp.state)
  if (exp.spans !== undefined && Number(log.spans) !== exp.spans)
    fail(name + ' spans ' + log.spans + ' != ' + exp.spans)
  const im = readPPM(path.join(dir, name + '.ppm'))
  if (im.w !== 800 || im.h !== 400) fail(name + ' bad PPM shape')
}
{
  const codeLog = lineLog(path.join(dir, 'code-dark.out'))
  if (codeLog.lang !== 'diff' || codeLog.state !== 'ok' ||
      Number(codeLog.spans) <= 0)
    fail('Code diff host_syntax log wrong: ' + JSON.stringify(codeLog))
  const codeDark = readPPM(path.join(dir, 'code-dark.ppm'))
  if (count(codeDark, colors.diffAdd, 0, 0, codeDark.w, codeDark.h - 20) <= 0)
    fail('code dark missing diff-add color')
  if (count(codeDark, colors.diffDel, 0, 0, codeDark.w, codeDark.h - 20) <= 0)
    fail('code dark missing diff-del color')
  if (count(codeDark, colors.diffHunk, 0, 0, codeDark.w, codeDark.h - 20) <= 0)
    fail('code dark missing diff-hunk color')
  const codeLight = readPPM(path.join(dir, 'code-light.ppm'))
  if (count(codeLight, colors.diffAdd, 0, 0, codeLight.w, codeLight.h - 20) <= 0)
    fail('code light missing diff-add color')
  if (count(codeLight, colors.diffDel, 0, 0, codeLight.w, codeLight.h - 20) <= 0)
    fail('code light missing diff-del color')
  if (count(codeLight, [ 253, 246, 227 ], 0, 0, codeLight.w, codeLight.h - 20) < 1000)
    fail('code light background missing')
  const codeTxt = fs.readFileSync(path.join(dir, 'code-rows.out'), 'utf8')
  if (!/service_row .*kind=diff-add .*actions=1/.test(codeTxt) ||
      !/service_row .*kind=diff-del .*actions=1/.test(codeTxt) ||
      !/service_row .*kind=diff-context .*actions=1/.test(codeTxt))
    fail('Code diff row metadata/actions logs missing')
}
{
  const txt = fs.readFileSync(path.join(dir, 'script.out'), 'utf8')
  const lines = txt.split('\n')
  const syn = lines.filter(l => l.startsWith('info host_syntax '))
  if (!syn.every(l => /engine=(tree-sitter|lexical|plain) parser=(tree-sitter|lexical|plain)/.test(l)))
    fail('host_syntax missing canonical engine/parser schema')
  const goMiss = syn.find(l => /lang=go cache=miss spans=(\d+) .*state=ok .*theme=dark/.test(l))
  if (!goMiss) fail('script missing Go cache=miss dark log')
  const missSpans = Number((goMiss.match(/spans=(\d+)/) || [])[ 1 ])
  const lightHit = syn.find(l => /lang=go cache=hit spans=(\d+) .*state=ok .*scanned=0 .*theme=light/.test(l))
  if (!lightHit) fail('theme switch light did not hit cache/scan=0')
  if (Number((lightHit.match(/spans=(\d+)/) || [])[ 1 ]) !== missSpans)
    fail('theme switch light spans changed')
  if (!syn.some(l => /lang=go cache=hit spans=\d+ .*state=ok .*scanned=0 .*theme=dark/.test(l)))
    fail('theme switch dark did not hit cache/scan=0')
  if (!syn.some(l => /lang=go cache=partial spans=\d+ .*state=ok .*dirty=1 .*theme=dark/.test(l)))
    fail('edit dirty invalidation cache=partial dirty=1 missing')
  if (!syn.some(l => /lang=go cache=hit spans=\d+ .*state=ok .*scanned=0 .*theme=dark/.test(l) &&
                     /misses=0 dirty=0/.test(l)))
    fail('post-edit cached render missing')
  const st = lines.filter(l => l.startsWith('info host_syntax_status '))
  if (st.length < 2 || !/enabled=1 flag=default lang=go/.test(st[ 0 ]))
    fail('syntax status log missing/wrong')
  const cmds = lines.filter(l => /^info host_command .*command="syntax status" source=direct context=service ok=1 result=ok/.test(l))
  if (cmds.length < 2) fail('syntax status command log missing')
  function step(n) { return path.join(dir, 'steps', 'step-' + String(n).padStart(2, '0') + '.ppm') }
  for (const n of [ 1, 3, 4, 6, 7, 8, 9 ]) {
    const im = readPPM(step(n))
    if (im.w !== 800 || im.h !== 400) fail('step ' + n + ' PPM shape')
  }
  const s1 = fs.readFileSync(step(1)), s3 = fs.readFileSync(step(3)), s4 = fs.readFileSync(step(4))
  if (Buffer.compare(s1, s3) === 0) fail('theme light switch PPM unchanged')
  if (Buffer.compare(s1, s4) !== 0) fail('theme dark revert PPM differs from step1')
  const i1 = readPPM(step(1)), i3 = readPPM(step(3))
  if (count(i1, tsColors.dark.keyword, 0, 0, i1.w, i1.h - 20) <= 0)
    fail('step1 dark missing keyword color')
  if (count(i3, tsColors.light.keyword, 0, 0, i3.w, i3.h - 20) <= 0)
    fail('step3 light missing keyword color')
  if (count(i3, [ 253, 246, 227 ], 0, 0, i3.w, i3.h - 20) < 1000)
    fail('step3 light background missing')
}
console.log('  m7t13 token/color/state/cache/degrade/PPM assertions PASS')
NODE
echo "test: PASS M7-T13 host token-span/colors/cache/edit/theme/degrade/PPM under Weston"

# Token must not appear in logs/output/workspace.
if grep -Fq "$M7T13_TOKEN_VALUE" "$M7T13_DIR"/*.out "$M7T13_DIR"/*.err \
   "$M7T13_DIR"/svc.* "$M7T13_WORK"/* 2>/dev/null; then
  echo "test: M7-T13 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T13 context died after host detach" >&2
  exit 1
}
cat >"$M7T13_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T13_SOCK" --token-file "$M7T13_TOKEN" --role command \
  --session ses_m7t13_quit <"$M7T13_DIR/quit.jsonl" \
  >"$M7T13_DIR/quit.out" 2>"$M7T13_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T13 service quit exit want 0 got $rc" >&2
  cat "$M7T13_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T13_SOCK" ] && [ ! -e "$M7T13_TOKEN" ] || {
  echo "test: M7-T13 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T13 host lexical syntax baseline/cache/theme/edit/diff/degrade/token under Weston"

