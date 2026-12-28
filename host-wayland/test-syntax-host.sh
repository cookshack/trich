#!/bin/sh
# M7-T18 tree-sitter host integration under headless Weston:
# Go/C/JSON/JS/Python tree-sitter highlighted frames + palette PPM change vs --no-syntax,
# broken/unterminated/random/oversize lexical fallback, large-file window
# request without full parse/blocking first frame, service stale revision +
# cancel, and theme recolor without reparse. Runs standalone or from
# test-headless.sh (which provides TRICH_TEST_RUNTIME/WAYLAND_DISPLAY).
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=${ROOT:-$(cd .. && pwd)}
BIN=${BIN:-$SCRIPT_DIR/tests/host-shim.sh}
GO_WRAPPER=${GO_WRAPPER:-$SCRIPT_DIR/tests/go-shim.sh}
AGENT_CLI=${AGENT_CLI:-$SCRIPT_DIR/tests/agent-shim.mjs}

if [ ! -x "$BIN" ]; then
  make
fi
# Ensure the Go wrapper is built before the service startup socket wait so a
# cold rebuild under load does not race the 10 s wait below.
"$GO_WRAPPER" --help >/dev/null 2>&1 || true

TMP="${TMPDIR:-/tmp}/trich-syntax-host-test.$$"
mkdir -p "$TMP/work" "$TMP/svc-runtime" "$TMP/svc-work" "$TMP/steps"
chmod 700 "$TMP/svc-runtime"
WL_RUNTIME=${TRICH_TEST_RUNTIME:-$TMP/wl-runtime}
WL_DISPLAY=${TRICH_TEST_WAYLAND_DISPLAY:-wayland-test}
OWN_WESTON=0
WESTON_PID=""
SVC_PID=""

cleanup() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ "$OWN_WESTON" = 1 ] && [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  [ -n "${KEEP_TMP:-}" ] || rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

if [ "$OWN_WESTON" = 1 ]; then
  mkdir -p "$WL_RUNTIME"
  chmod 700 "$WL_RUNTIME"
  XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
    --backend=headless-backend.so --socket="$WL_DISPLAY" --use-pixman \
    --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
  WESTON_PID=$!
  i=0
  while [ ! -S "$WL_RUNTIME/$WL_DISPLAY" ] && [ "$i" -lt 250 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$WL_RUNTIME/$WL_DISPLAY" ] || {
    echo "test: M7-T18 weston socket did not appear" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  }
elif [ ! -S "$WL_RUNTIME/$WL_DISPLAY" ]; then
  # Standalone invocation without a provided runtime: start a private Weston.
  OWN_WESTON=1
  WL_RUNTIME="$TMP/wl-runtime"
  WL_DISPLAY=wayland-test
  mkdir -p "$WL_RUNTIME"
  chmod 700 "$WL_RUNTIME"
  XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
    --backend=headless-backend.so --socket="$WL_DISPLAY" --use-pixman \
    --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
  WESTON_PID=$!
  i=0
  while [ ! -S "$WL_RUNTIME/$WL_DISPLAY" ] && [ "$i" -lt 250 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$WL_RUNTIME/$WL_DISPLAY" ] || {
    echo "test: M7-T18 weston socket did not appear" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  }
fi

node - "$TMP/work" "$TMP/svc-work" "$TMP" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ work, svcWork, tmp ] = process.argv.slice(2)
const go = `// comment line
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
`
const c = `#include <stdio.h>
/* c block
   comment */
static int add(int a, int b) {
    return a + b * 3;
}
int main(void) { printf("hi %d", NULL); return 0; }
`
const json = `{
  "name": "trich",
  "count": 42,
  "ok": true,
  "none": null
}
`
const broken = `package main

func broken( {
	msg := "unterminated
	/* comment
func main() {
`
const unterminated = `package main
/*
never closed comment
func main() {
`
const brokenString = `package main
func f() {
	s := "unterminated
	return
}
`
const brokenBrace = `package main
func f() {
	x := (1 + }
}
`
const lf = `package main

// comment crlf
func f() {
	return "x"
}
`
const italic = `package p
// llllllllllllllllllll
`
const plain = `package p

func f() int {
	return 42
}
`
const hugeLines = []
for (let i = 0; i < 400; i++)
  hugeLines.push('var v' + String(i).padStart(3, '0') + ' = "' + 'x'.repeat(900) + '"')
const huge = hugeLines.join('\n') + '\n'

function makeGoBig(lines, targetBytes) {
  let nc = 0
  let varBytes = 0
  for (let i = 1; i < lines; i++) {
    if (i % 2 === 1) nc++
    else {
      const num = String(i).padStart(6, '0')
      varBytes += ('var v' + num + ' = ' + String(i % 10)).length + 1
    }
  }
  let commentFixed = 0
  for (let i = 1; i < lines; i += 2)
    commentFixed += ('// c' + String(i).padStart(6, '0') + ' ').length + 1
  const extra = targetBytes - ('package main\n'.length + varBytes + commentFixed)
  const basePad = Math.floor(extra / nc)
  const rem = extra % nc
  const parts = [ 'package main' ]
  let ci = 0
  let outBytes = 'package main\n'.length
  for (let i = 1; i < lines; i++) {
    let line
    if (i % 2 === 1) {
      const pad = basePad + (ci < rem ? 1 : 0)
      ci++
      line = '// c' + String(i).padStart(6, '0') + ' ' + 'x'.repeat(pad)
    }
    else {
      const num = String(i).padStart(6, '0')
      line = 'var v' + num + ' = ' + String(i % 10)
    }
    parts.push(line)
    outBytes += line.length + 1
  }
  const text = parts.join('\n') + '\n'
  if (Buffer.byteLength(text) !== targetBytes)
    throw new Error('makeGoBig size ' + Buffer.byteLength(text) + ' != ' + targetBytes)
  return text
}

const timeoutParts = [ 'package main' ]
for (let i = 1; i < 5000; i++) {
  if (i % 3 === 0)
    timeoutParts.push('// comment ' + String(i).padStart(5, '0') + ' ' + 'y'.repeat(20))
  else if (i % 3 === 1)
    timeoutParts.push('var t' + String(i).padStart(5, '0') + ' = ' + String(i % 10))
  else
    timeoutParts.push('func fn' + String(i).padStart(5, '0') + '() int { return ' + String(i % 10) + ' }')
}
const timeoutGo = timeoutParts.join('\n') + '\n'
const big1 = makeGoBig(20000, 1048576)
const big10 = makeGoBig(200000, 10 * 1048576)

Fs.writeFileSync(Path.join(work, 'sample.go'), go)
Fs.writeFileSync(Path.join(work, 'sample.c'), c)
Fs.writeFileSync(Path.join(work, 'sample.json'), json)
Fs.writeFileSync(Path.join(work, 'sample.js'), `// js comment
const MAX_ITEMS = 32
class Greeter {
  greet(name) {
    return "hello " + name + 42
  }
}
function add(a, b) {
  return a + b
}
`)
Fs.writeFileSync(Path.join(work, 'sample.py'), `# py comment
MAX_ITEMS = 32
class Greeter:
    def greet(self, name):
        return "hello " + name + str(42)
`)
const sql = `-- sql comment
CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  name VARCHAR(80) NOT NULL,
  active BOOLEAN DEFAULT true,
  score DOUBLE PRECISION
);
/* block comment */
INSERT INTO users (id, name, active) VALUES (1, 'Ada', false);
SELECT name, score FROM users WHERE active = true ORDER BY score DESC;
`
const brokenSql = `SELECT * FROM ;
/* unterminated comment
INSERT INTO t VALUES ('oops);
`
const html = `<!DOCTYPE html>
<!-- html comment -->
<html lang="en">
  <head>
    <title>Trich</title>
  </head>
  <body class="main">
    <h1 id="title">Hello</h1>
    <p data-x="42">Text &amp; more</p>
  </body>
</html>
`
const brokenHtml = `<!DOCTYPE html>
<!-- unterminated comment
<div class="x">
  <span>broken
</div>
`
const xml = `<?xml version="1.0" encoding="UTF-8"?>
<!-- xml comment -->
<root id="1" count="42">
  <item name="first">Hello &amp; XML</item>
  <![CDATA[<raw>text</raw>]]>
</root>
`
const brokenXml = `<?xml version="1.0"?>
<!-- unterminated comment
<root><child>text</root>
`
const makefile = `# make comment
CC := cc
CFLAGS := -O2 -Wall
VERSION := 42
.PHONY: all clean
ifeq ($(DEBUG),1)
CFLAGS += -g
endif
all: app
app: main.o util.o
	$(CC) $(CFLAGS) -o $@ $^
	@echo "built" 42
main.o: main.c
	$(CC) $(CFLAGS) -c main.c
clean:
	rm -f app *.o
`
const brokenMake = `ifeq (1,1)
all:
	echo "oops
`
const cmake = `cmake_minimum_required(VERSION 3.16)
project(demo LANGUAGES C)
# cmake comment
option(DEMO_TESTS "Enable tests" ON)
set(SOURCES main.c util.c)
set(BUILD_ID 42)
if(DEMO_TESTS)
  message(STATUS "tests ON")
endif()
add_executable(demo \${SOURCES})
target_link_libraries(demo PRIVATE m)
find_package(Threads REQUIRED)
`
const brokenCmake = `if(TRUE)
set(X "unterminated
endif()
`
Fs.writeFileSync(Path.join(work, 'sample.sql'), sql)
Fs.writeFileSync(Path.join(work, 'broken.sql'), brokenSql)
Fs.writeFileSync(Path.join(work, 'sample.html'), html)
Fs.writeFileSync(Path.join(work, 'sample.htm'), html)
Fs.writeFileSync(Path.join(work, 'broken.html'), brokenHtml)
Fs.writeFileSync(Path.join(work, 'sample.xml'), xml)
Fs.writeFileSync(Path.join(work, 'sample.svg'), xml)
Fs.writeFileSync(Path.join(work, 'broken.xml'), brokenXml)
Fs.writeFileSync(Path.join(work, 'Makefile'), makefile)
Fs.writeFileSync(Path.join(work, 'GNUmakefile'), makefile)
Fs.writeFileSync(Path.join(work, 'rules.mk'), makefile)
Fs.writeFileSync(Path.join(work, 'broken.mk'), brokenMake)
Fs.writeFileSync(Path.join(work, 'CMakeLists.txt'), cmake)
Fs.writeFileSync(Path.join(work, 'module.cmake'), cmake)
Fs.writeFileSync(Path.join(work, 'config.cmake.in'), cmake)
Fs.writeFileSync(Path.join(work, 'broken.cmake'), brokenCmake)
Fs.writeFileSync(Path.join(work, 'unsupported.rb'),
  'just plain text\nsecond line\n')
Fs.writeFileSync(Path.join(work, 'broken.go'), broken)
Fs.writeFileSync(Path.join(work, 'unterminated.go'), unterminated)
Fs.writeFileSync(Path.join(work, 'broken_string.go'), brokenString)
Fs.writeFileSync(Path.join(work, 'broken_brace.go'), brokenBrace)
Fs.writeFileSync(Path.join(work, 'unsupported.sh'),
  '# shell comment\nname="world"\nif [ "$name" = "world" ]; then\n  echo "hello" $name 42\nfi\n')
Fs.writeFileSync(Path.join(work, 'sample_lf.go'), lf)
Fs.writeFileSync(Path.join(work, 'sample_crlf.go'), lf.replace(/\n/g, '\r\n'))
Fs.writeFileSync(Path.join(work, 'italic.go'), italic)
Fs.writeFileSync(Path.join(work, 'plain.go'), plain)
Fs.writeFileSync(Path.join(work, 'invalid_utf8.go'), Buffer.concat([
  Buffer.from('package main\n// bad '), Buffer.from([ 0xff, 0xfe, 0x80 ]),
  Buffer.from(' line\nvar s = "ok '), Buffer.from([ 0xff ]),
  Buffer.from('"\nfunc f() {}\n')
]))
Fs.writeFileSync(Path.join(work, 'nul.go'), Buffer.concat([
  Buffer.from('package main\n'), Buffer.from('var x = 1\0bad\n'),
  Buffer.from('func f() {}\n')
]))
Fs.writeFileSync(Path.join(work, 'control.go'), Buffer.concat([
  Buffer.from('package main\n'), Buffer.from('// ctl '),
  Buffer.from([ 1, 2, 31, 127 ]), Buffer.from(' end\nfunc f() {}\n')
]))
Fs.writeFileSync(Path.join(work, 'longline.go'), 'x'.repeat(100000))
const rngState = { x: 123456789 }
function rnd() {
  rngState.x = (1103515245 * rngState.x + 12345) & 0x7fffffff
  return rngState.x & 255
}
const random = Buffer.alloc(512)
for (let i = 0; i < random.length; i++) random[i] = rnd()
Fs.writeFileSync(Path.join(work, 'random.go'), random)
Fs.writeFileSync(Path.join(work, 'big.go'), huge)
Fs.writeFileSync(Path.join(work, 'big1.go'), big1)

Fs.writeFileSync(Path.join(svcWork, 'sample.go'), go)
Fs.writeFileSync(Path.join(svcWork, 'sample.c'), c)
Fs.writeFileSync(Path.join(svcWork, 'sample.json'), json)
Fs.writeFileSync(Path.join(svcWork, 'sample.sql'), sql)
Fs.writeFileSync(Path.join(svcWork, 'sample.html'), html)
Fs.writeFileSync(Path.join(svcWork, 'sample.xml'), xml)
Fs.writeFileSync(Path.join(svcWork, 'Makefile'), makefile)
Fs.writeFileSync(Path.join(svcWork, 'CMakeLists.txt'), cmake)
Fs.writeFileSync(Path.join(svcWork, 'sample2.go'),
  'package extra\n\nfunc two() int { return 2 }\n')
Fs.writeFileSync(Path.join(svcWork, 'sample3.go'),
  'package extra\n\nfunc three() int { return 3 }\n')
Fs.writeFileSync(Path.join(svcWork, 'big.go'), huge)
Fs.writeFileSync(Path.join(svcWork, 'timeout.go'), timeoutGo)
Fs.writeFileSync(Path.join(svcWork, 'big1.go'), big1)
Fs.writeFileSync(Path.join(svcWork, 'big1b.go'), big1)
Fs.writeFileSync(Path.join(svcWork, 'big10.go'), big10)
Fs.writeFileSync(Path.join(tmp, 'big1.base'), big1)
Fs.writeFileSync(Path.join(tmp, 'empty.txt'), '')
NODE

fail() {
  echo "test: M7-T18 $*" >&2
  exit 1
}

# Flag validation (rejected before display setup).
check_flag() {
  name=$1
  want=$2
  shift 2
  set +e
  "$BIN" --exit-after-ready "$@" >"$TMP/flag-$name.out" 2>"$TMP/flag-$name.err"
  rc=$?
  set -e
  [ "$rc" -ne 0 ] || fail "--$name invalid form accepted"
  grep -q "$want" "$TMP/flag-$name.err" || {
    cat "$TMP/flag-$name.err" >&2 || true
    fail "--$name rejection message missing: $want"
  }
}
check_flag lexical-value 'invalid --lexical-syntax value' --lexical-syntax=1
check_flag timeout-missing 'requires a value' --syntax-timeout-ms
check_flag timeout-alpha 'invalid --syntax-timeout-ms' --syntax-timeout-ms nope
check_flag timeout-negative 'invalid --syntax-timeout-ms' --syntax-timeout-ms -1
check_flag timeout-high 'invalid --syntax-timeout-ms' --syntax-timeout-ms 600001

run_core() {
  name=$1
  file=$2
  shift 2
  out="$TMP/$name.out"
  err="$TMP/$name.err"
  ppm="$TMP/$name.ppm"
  start_ms=$(date +%s%3N)
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
    timeout 30 "$BIN" --exit-after-ready --width 800 --height 400 "$@" \
    --ppm "$ppm" "$TMP/work/$file" >"$out" 2>"$err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: M7-T18 core $name exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  }
  [ "$rc" -eq 0 ] || exit 1
  if grep -q '^info warning=frame_wait_timeout' "$out"; then
    fail "core $name frame wait timeout"
  fi
  grep -q '^info host_syntax ' "$out" || {
    echo "test: M7-T18 core $name missing host_syntax log" >&2
    cat "$out" >&2 || true
    exit 1
  }
  end_ms=$(date +%s%3N)
  LAST_CORE_MS=$((end_ms - start_ms))
}

for spec in go:sample.go c:sample.c json:sample.json js:sample.js py:sample.py \
            sql:sample.sql html:sample.html xml:sample.xml make:Makefile \
            cmake:CMakeLists.txt; do
  key=${spec%%:*}
  file=${spec#*:}
  for theme in dark light; do
    run_core "$key-$theme" "$file" --theme "$theme"
  done
  run_core "$key-nosyntax" "$file" --no-syntax
  run_core "$key-lexical" "$file" --lexical-syntax --theme dark
done
run_core html-htm sample.htm --theme dark
run_core xml-svg sample.svg --theme dark
run_core make-gnu GNUmakefile --theme dark
run_core make-mk rules.mk --theme dark
run_core cmake-module module.cmake --theme dark
run_core cmake-in config.cmake.in --theme dark
run_core broken-sql broken.sql --theme dark
run_core broken-html broken.html --theme dark
run_core broken-xml broken.xml --theme dark
run_core broken-make broken.mk --theme dark
run_core broken-cmake broken.cmake --theme dark
run_core broken-sql-lex broken.sql --lexical-syntax --theme dark
run_core broken-html-lex broken.html --lexical-syntax --theme dark
run_core broken-xml-lex broken.xml --lexical-syntax --theme dark
run_core broken-make-lex broken.mk --lexical-syntax --theme dark
run_core broken-cmake-lex broken.cmake --lexical-syntax --theme dark
run_core unsupported-rb unsupported.rb --theme dark
run_core unsupported-rb-nosyntax unsupported.rb --no-syntax --theme dark
"$BIN" --help 2>&1 | grep -q 'Languages: tree-sitter go/c/js/ts/python/json/sql/html/xml/make/cmake' || {
  echo "test: M7-T18 --help missing supported language list" >&2
  exit 1
}
run_core broken broken.go
run_core unterminated unterminated.go
run_core broken_string broken_string.go
run_core broken_brace broken_brace.go
run_core unsupported unsupported.sh
run_core random random.go
run_core longline longline.go
run_core invalid invalid_utf8.go
run_core nul nul.go
run_core control control.go
run_core lf sample_lf.go
run_core crlf sample_crlf.go
run_core timeout-off sample.go --syntax-timeout-ms 0
run_core italic-dark italic.go --theme dark
run_core italic-light italic.go --theme light
run_core italic-dark-nosyntax italic.go --theme dark --no-syntax
run_core italic-light-nosyntax italic.go --theme light --no-syntax
run_core plain-dark plain.go --theme dark
run_core plain-dark-nosyntax plain.go --theme dark --no-syntax
run_core big big.go
BIG_CORE_MS=$LAST_CORE_MS

grep -q '^info host_syntax_req .*engine=tree-sitter parser=tree-sitter .*full_doc=0$' "$TMP/big.out" || {
  echo "test: M7-T18 big core request missing window full_doc=0" >&2
  grep '^info host_syntax_req' "$TMP/big.out" >&2 || true
  exit 1
}
grep -q '^info host_syntax_req .*full_doc=1' "$TMP/big.out" && fail "big core submitted full_doc=1"
grep -q '^info host_syntax_req .*window=0:' "$TMP/big.out" || fail "big core missing window range"
grep -q '^info host_syntax .*engine=tree-sitter parser=tree-sitter .*status=pending .*full_doc=0 .*fallback=1 .*pending=1' "$TMP/big.out" || {
  echo "test: M7-T18 big core first frame not pending/async" >&2
  grep '^info host_syntax ' "$TMP/big.out" >&2 || true
  exit 1
}
[ "$BIG_CORE_MS" -lt 4000 ] || fail "big core first frame blocked ${BIG_CORE_MS}ms"

TMP="$TMP" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TMP
function fail(m) { console.error('test: M7-T18 ' + m); process.exit(1) }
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
  return { w, h, data }
}
function count(im, rgb) {
  let n = 0
  for (let i = 0; i < im.data.length; i += 3)
    if (im.data[i] === rgb[0] && im.data[i + 1] === rgb[1] &&
        im.data[i + 2] === rgb[2]) n++
  return n
}
function bufferBytes(im) {
  const out = []
  // Skip top bar (19px) and per-pane modeline row (19px): compare buffer only.
  for (let y = 38; y < im.h; y++) {
    const off = y * im.w * 3
    for (let x = 0; x < im.w * 3; x++) out.push(im.data[off + x])
  }
  return Buffer.from(out)
}
function syn(name) {
  const txt = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8')
  const m = txt.match(/^info host_syntax (.*)$/m)
  if (!m) fail('missing host_syntax log ' + name)
  const f = {}
  for (const part of m[1].split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
function inkCount(im) {
  let ink = 0
  for (let y = 20; y < im.h; y++) {
    for (let x = 0; x < im.w; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] !== 0 || im.data[i + 1] !== 43 || im.data[i + 2] !== 54)
        ink++
    }
  }
  return ink
}
function maskDiff(a, b, bg, threshold = 0) {
  let diff = 0, minX = 1e9, maxX = -1, minY = 1e9, maxY = -1
  for (let y = 20; y < a.h; y++) {
    for (let x = 0; x < a.w; x++) {
      const i = (y * a.w + x) * 3
      const ma = Math.abs(a.data[i] - bg[0]) > threshold ||
                 Math.abs(a.data[i + 1] - bg[1]) > threshold ||
                 Math.abs(a.data[i + 2] - bg[2]) > threshold
      const mb = Math.abs(b.data[i] - bg[0]) > threshold ||
                 Math.abs(b.data[i + 1] - bg[1]) > threshold ||
                 Math.abs(b.data[i + 2] - bg[2]) > threshold
      if (ma !== mb) {
        diff++
        if (x < minX) minX = x
        if (x > maxX) maxX = x
        if (y < minY) minY = y
        if (y > maxY) maxY = y
      }
    }
  }
  return { diff, minX, maxX, minY, maxY }
}
const tsPalettes = {
  dark: {
    comment: [216, 77, 142], keyword: [42, 161, 152],
    string: [133, 153, 0], number: [125, 129, 200], type: [38, 139, 210],
    fn: [209, 96, 47], variable: [131, 148, 150], constant: [181, 137, 0],
    preproc: [176, 123, 208], error: [224, 74, 69],
  },
  light: {
    comment: [101, 123, 131], keyword: [27, 110, 163],
    string: [93, 120, 16], number: [127, 109, 16], type: [29, 126, 123],
    fn: [203, 75, 22], variable: [7, 54, 66], constant: [211, 54, 130],
    preproc: [137, 50, 103], error: [220, 50, 47],
  },
}
const specs = {
  go: { lang: 'go', file: 'go', classes: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn', 'constant' ] },
  c: { lang: 'c', file: 'c', classes: [ 'comment', 'keyword', 'string', 'number', 'fn', 'constant', 'preproc' ] },
  json: { lang: 'json', file: 'json', classes: [ 'string', 'number', 'constant' ] },
  js: { lang: 'js', file: 'js', classes: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn', 'constant' ] },
  py: { lang: 'python', file: 'py', classes: [ 'comment', 'keyword', 'string', 'number', 'type', 'fn', 'constant' ] },
  sql: { lang: 'sql', file: 'sql', classes: [ 'comment', 'keyword', 'string', 'number', 'type', 'constant' ] },
  html: { lang: 'html', file: 'html', classes: [ 'comment', 'string', 'type', 'variable', 'constant' ] },
  xml: { lang: 'xml', file: 'xml', classes: [ 'comment', 'keyword', 'string', 'number', 'type', 'variable', 'constant' ] },
  make: { lang: 'make', file: 'make', classes: [ 'comment', 'keyword', 'string', 'number', 'constant' ] },
  cmake: { lang: 'cmake', file: 'cmake', classes: [ 'comment', 'keyword', 'string', 'number', 'fn', 'constant' ] },
}
for (const [ key, spec ] of Object.entries(specs)) {
  for (const theme of [ 'dark', 'light' ]) {
    const log = syn(key + '-' + theme)
    if (log.lang !== spec.lang) fail(key + '/' + theme + ' lang ' + log.lang)
    if (log.engine !== 'tree-sitter' || log.parser !== 'tree-sitter' ||
        log.legacy_engine !== 'syntax' || log.status !== 'ready' ||
        log.state !== 'ok' || log.fallback !== '0')
      fail(key + '/' + theme + ' not tree-sitter ready: ' + JSON.stringify(log))
    if (Number(log.spans) <= 0) fail(key + '/' + theme + ' zero spans')
    if (log.revision !== '1' || log.full_doc !== '1')
      fail(key + '/' + theme + ' revision/window wrong: ' + JSON.stringify(log))
    const reqTxt = Fs.readFileSync(Path.join(dir, key + '-' + theme + '.out'), 'utf8')
    if (!/^info host_syntax_req .*engine=tree-sitter parser=tree-sitter .*full_doc=1/m.test(reqTxt))
      fail(key + '/' + theme + ' missing full_doc request log')
    const im = readPPM(Path.join(dir, key + '-' + theme + '.ppm'))
    if (im.w !== 800 || im.h !== 400) fail(key + '/' + theme + ' PPM shape')
    for (const cls of spec.classes) {
      if (count(im, tsPalettes[theme][cls]) <= 0)
        fail(key + '/' + theme + ' missing tree-sitter ' + cls + ' palette color')
    }
    const ns = readPPM(Path.join(dir, key + '-nosyntax.ppm'))
    if (Buffer.compare(bufferBytes(im), bufferBytes(ns)) === 0)
      fail(key + '/' + theme + ' PPM identical to --no-syntax')
    const nsLog = syn(key + '-nosyntax')
    if (nsLog.engine !== 'plain' || nsLog.parser !== 'plain' ||
        nsLog.legacy_engine !== 'fallback' || nsLog.status !== 'fallback' ||
        nsLog.reason !== 'disabled' || nsLog.state !== 'disabled' ||
        nsLog.fallback !== '1' || Number(nsLog.spans) !== 0)
      fail(key + ' --no-syntax fallback log wrong: ' + JSON.stringify(nsLog))
  }
  const lex = syn(key + '-lexical')
  if (lex.engine !== 'lexical' || lex.parser !== 'lexical' ||
      lex.legacy_engine !== 'fallback' || lex.status !== 'fallback' ||
      lex.reason !== 'lexical_baseline' || lex.state !== 'ok' ||
      lex.fallback !== '1' || Number(lex.spans) <= 0)
    fail(key + ' --lexical-syntax log wrong: ' + JSON.stringify(lex))
  const lexIm = readPPM(Path.join(dir, key + '-lexical.ppm'))
  const lexNs = readPPM(Path.join(dir, key + '-nosyntax.ppm'))
  const lexTs = readPPM(Path.join(dir, key + '-dark.ppm'))
  if (Buffer.compare(bufferBytes(lexIm), bufferBytes(lexNs)) === 0)
    fail(key + ' lexical baseline PPM identical to --no-syntax')
  if (Buffer.compare(bufferBytes(lexIm), bufferBytes(lexTs)) === 0)
    fail(key + ' lexical baseline PPM identical to tree-sitter palette')
}
for (const name of [ 'broken', 'unterminated', 'broken_string', 'broken_brace' ]) {
  const log = syn(name)
  if (log.engine !== 'tree-sitter' || log.parser !== 'tree-sitter' ||
      log.status !== 'ready' || log.state !== 'ok' ||
      log.root_error !== '1' || log.fallback !== '0' || Number(log.spans) <= 0)
    fail(name + ' recovered error log wrong: ' + JSON.stringify(log))
  const im = readPPM(Path.join(dir, name + '.ppm'))
  if (count(im, tsPalettes.dark.error) <= 13)
    fail(name + ' missing tree-sitter error-class color')
}
for (const [ name, lang ] of [
  [ 'broken-sql', 'sql' ], [ 'broken-html', 'html' ], [ 'broken-xml', 'xml' ],
  [ 'broken-make', 'make' ], [ 'broken-cmake', 'cmake' ],
]) {
  const log = syn(name)
  if (log.lang !== lang || log.engine !== 'tree-sitter' ||
      log.parser !== 'tree-sitter' || log.legacy_engine !== 'syntax' ||
      log.status !== 'ready' || log.state !== 'ok' ||
      log.root_error !== '1' || log.fallback !== '0' || Number(log.spans) <= 0)
    fail(name + ' recovered tree-sitter error log wrong: ' + JSON.stringify(log))
  const im = readPPM(Path.join(dir, name + '.ppm'))
  if (count(im, tsPalettes.dark.error) <= 13)
    fail(name + ' missing tree-sitter error-class color')
  const lex = syn(name + '-lex')
  if (lex.lang !== lang || lex.engine !== 'lexical' ||
      lex.parser !== 'lexical' || lex.status !== 'fallback' ||
      lex.reason !== 'lexical_baseline' || lex.state !== 'ok' ||
      lex.fallback !== '1' || Number(lex.spans) <= 0)
    fail(name + '-lex broken lexical fallback log wrong: ' + JSON.stringify(lex))
  if (inkCount(readPPM(Path.join(dir, name + '-lex.ppm'))) <= 0)
    fail(name + '-lex PPM has no ink')
}
for (const [ name, lang ] of [
  [ 'html-htm', 'html' ], [ 'xml-svg', 'xml' ], [ 'make-gnu', 'make' ],
  [ 'make-mk', 'make' ], [ 'cmake-module', 'cmake' ],
  [ 'cmake-in', 'cmake' ],
]) {
  const log = syn(name)
  if (log.lang !== lang || log.engine !== 'tree-sitter' ||
      log.parser !== 'tree-sitter' || log.status !== 'ready' ||
      log.state !== 'ok' || log.fallback !== '0' || Number(log.spans) <= 0)
    fail(name + ' detection/tree-sitter log wrong: ' + JSON.stringify(log))
}
{
  const unsupported = syn('unsupported')
  if (unsupported.engine !== 'lexical' || unsupported.parser !== 'lexical' ||
      unsupported.status !== 'fallback' || unsupported.fallback !== '1' ||
      unsupported.reason !== 'lexical_fallback' || unsupported.state !== 'ok')
    fail('unsupported language lexical fallback log wrong: ' + JSON.stringify(unsupported))
  const plain = syn('unsupported-rb')
  if (plain.lang !== 'plain' || plain.engine !== 'plain' ||
      plain.parser !== 'plain' || plain.status !== 'fallback' ||
      plain.reason !== 'unsupported_language' || plain.state !== 'unsupported' ||
      plain.fallback !== '1' || Number(plain.spans) !== 0)
    fail('unsupported .rb plain fallback log wrong: ' + JSON.stringify(plain))
  const plainNs = syn('unsupported-rb-nosyntax')
  if (plainNs.reason !== 'disabled' || Number(plainNs.spans) !== 0)
    fail('unsupported .rb --no-syntax log wrong: ' + JSON.stringify(plainNs))
  const rbIm = readPPM(Path.join(dir, 'unsupported-rb.ppm'))
  const rbNs = readPPM(Path.join(dir, 'unsupported-rb-nosyntax.ppm'))
  if (Buffer.compare(bufferBytes(rbIm), bufferBytes(rbNs)) !== 0)
    fail('unsupported .rb PPM differs from --no-syntax')
  const random = syn('random')
  if (random.engine !== 'lexical' || random.status !== 'fallback' ||
      random.fallback !== '1' || Number(random.spans) !== 0 ||
      !['invalid', 'budget', 'overflow'].includes(random.state))
    fail('random fallback log wrong: ' + JSON.stringify(random))
  const longline = syn('longline')
  if (longline.engine !== 'lexical' || longline.status !== 'fallback' ||
      longline.reason !== 'line_bytes_cap' || longline.state !== 'budget' ||
      Number(longline.spans) !== 0)
    fail('longline oversize fallback log wrong: ' + JSON.stringify(longline))
  for (const name of [ 'invalid', 'control' ]) {
    const log = syn(name)
    if (log.engine !== 'lexical' || log.parser !== 'lexical' ||
        log.status !== 'fallback' || log.state !== 'invalid' ||
        log.reason !== 'line_precheck' || log.fallback !== '1' ||
        Number(log.spans) !== 0)
      fail(name + ' invalid-byte fallback log wrong: ' + JSON.stringify(log))
    if (inkCount(readPPM(Path.join(dir, name + '.ppm'))) <= 0)
      fail(name + ' PPM has no ink')
  }
  const nul = syn('nul')
  if (nul.state !== 'ok' || nul.engine !== 'tree-sitter' ||
      nul.parser !== 'tree-sitter' || nul.status !== 'ready' ||
      nul.root_error !== '0' || Number(nul.lines) !== 2 ||
      Number(nul.spans) <= 0)
    fail('nul truncated-prefix log wrong: ' + JSON.stringify(nul))
  if (inkCount(readPPM(Path.join(dir, 'nul.ppm'))) <= 0)
    fail('nul PPM has no ink')
  const timeoutOff = syn('timeout-off')
  if (timeoutOff.engine !== 'tree-sitter' || timeoutOff.parser !== 'tree-sitter' ||
      timeoutOff.status !== 'ready' || timeoutOff.fallback !== '0' ||
      Number(timeoutOff.spans) <= 0)
    fail('--syntax-timeout-ms 0 log wrong: ' + JSON.stringify(timeoutOff))
  const big = syn('big')
  if (big.engine !== 'tree-sitter' || big.parser !== 'tree-sitter' ||
      big.status !== 'pending' || big.fallback !== '1' ||
      big.full_doc !== '0' || big.pending !== '1')
    fail('big pending window log wrong: ' + JSON.stringify(big))
  for (const name of [ 'broken', 'unterminated', 'broken_string', 'broken_brace',
                       'unsupported', 'random', 'longline', 'invalid', 'nul',
                       'control', 'big' ]) {
    const im = readPPM(Path.join(dir, name + '.ppm'))
    if (im.w !== 800 || im.h !== 400) fail(name + ' bad PPM shape')
    if (inkCount(im) <= 0) fail(name + ' PPM has no ink')
  }
}
{
  const lf = syn('lf'), crlf = syn('crlf')
  for (const [ name, log ] of [ [ 'lf', lf ], [ 'crlf', crlf ] ]) {
    if (log.engine !== 'tree-sitter' || log.status !== 'ready' ||
        log.state !== 'ok' || log.root_error !== '0' ||
        Number(log.spans) <= 0)
      fail(name + ' CRLF/LF tree-sitter log wrong: ' + JSON.stringify(log))
  }
  const lfIm = readPPM(Path.join(dir, 'lf.ppm'))
  const crlfIm = readPPM(Path.join(dir, 'crlf.ppm'))
  if (Buffer.compare(bufferBytes(lfIm), bufferBytes(crlfIm)) !== 0)
    fail('CRLF buffer pixels differ from LF')
  if (count(crlfIm, tsPalettes.dark.keyword) <= 0 ||
      count(crlfIm, tsPalettes.dark.comment) <= 0)
    fail('CRLF fixture missing keyword/comment colors')
}
for (const theme of [ 'dark', 'light' ]) {
  const log = syn('italic-' + theme)
  if (log.engine !== 'tree-sitter' || log.status !== 'ready' ||
      Number(log.spans) <= 0)
    fail('italic/' + theme + ' tree-sitter log wrong: ' + JSON.stringify(log))
  const im = readPPM(Path.join(dir, 'italic-' + theme + '.ppm'))
  const ns = readPPM(Path.join(dir, 'italic-' + theme + '-nosyntax.ppm'))
  if (count(im, tsPalettes[theme].comment) <= 0)
    fail('italic/' + theme + ' missing comment palette color')
  const bg = theme === 'dark' ? [ 0, 43, 54 ] : [ 253, 246, 227 ]
  const diff = maskDiff(im, ns, bg)
  if (diff.diff > 16)
    fail('comment glyph mask changed shape (italic shear present?): ' + JSON.stringify(diff))
  const nsLog = syn('italic-' + theme + '-nosyntax')
  if (nsLog.engine !== 'plain' || nsLog.reason !== 'disabled')
    fail('italic/' + theme + ' --no-syntax log wrong')
}
{
  const plain = readPPM(Path.join(dir, 'plain-dark.ppm'))
  const plainNs = readPPM(Path.join(dir, 'plain-dark-nosyntax.ppm'))
  const diff = maskDiff(plain, plainNs, [ 0, 43, 54 ])
  /* Syntax colors (base0 variables vs base1 plain text) can round a handful
   * of lowest-alpha antialias pixels differently against the dark background;
   * shape shear would move hundreds of pixels. */
  if (diff.diff > 16)
    fail('no-comment syntax changed glyph mask vs --no-syntax: ' + JSON.stringify(diff))
}
console.log('  m7t18 core highlighted/lexical/plain-comment/error/bytes/CRLF/window/PPM assertions PASS')
NODE

# ---- 3 concurrent 1MiB/20k core host jobs: bounded ready/RSS + PPM equality.
m7t28_time=/usr/bin/time
[ -x "$m7t28_time" ] || m7t28_time=""
m7t28_conc_pids=""
for i in 1 2 3; do
  (
    start_ms=$(date +%s%3N)
    set +e
    if [ -n "$m7t28_time" ]; then
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
        "$m7t28_time" -v -o "$TMP/conc$i.time" \
        timeout 30 "$BIN" --exit-after-ready --width 800 --height 400 \
        --ppm "$TMP/conc$i.ppm" "$TMP/work/big1.go" \
        >"$TMP/conc$i.out" 2>"$TMP/conc$i.err"
      rc=$?
    else
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
        timeout 30 "$BIN" --exit-after-ready --width 800 --height 400 \
        --ppm "$TMP/conc$i.ppm" "$TMP/work/big1.go" \
        >"$TMP/conc$i.out" 2>"$TMP/conc$i.err"
      rc=$?
    fi
    end_ms=$(date +%s%3N)
    echo "$rc" >"$TMP/conc$i.rc"
    echo "$((end_ms - start_ms))" >"$TMP/conc$i.wall"
  ) &
  m7t28_conc_pids="$m7t28_conc_pids $!"
done
for m7t28_pid in $m7t28_conc_pids; do
  wait "$m7t28_pid"
done
for i in 1 2 3; do
  [ "$(cat "$TMP/conc$i.rc")" -eq 0 ] || {
    cat "$TMP/conc$i.out" "$TMP/conc$i.err" >&2 || true
    fail "3-job core $i exited $(cat "$TMP/conc$i.rc")"
  }
  ! grep -q '^info warning=frame_wait_timeout' "$TMP/conc$i.out" ||
    fail "3-job core $i frame wait timeout"
  grep -q '^info host_syntax .*engine=tree-sitter .*status=ready .*revision=1 .*window=0:.*full_doc=0' "$TMP/conc$i.out" || {
    grep '^info host_syntax ' "$TMP/conc$i.out" >&2 || true
    fail "3-job core $i missing ready window syntax log"
  }
done
TMP="$TMP" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TMP
function fail(m) { console.error('test: M7-T18 ' + m); process.exit(1) }
const metrics = []
for (const i of [ 1, 2, 3 ]) {
  const err = Fs.readFileSync(Path.join(dir, 'conc' + i + '.err'), 'utf8')
  const m = err.match(/^stage ready ms=([0-9.]+)/m)
  if (!m) fail('3-job core ' + i + ' missing stage ready')
  const readyMs = Number(m[1])
  if (readyMs > 5000) fail('3-job core ' + i + ' ready latency ' + readyMs + 'ms > 5000ms')
  const wall = Number(Fs.readFileSync(Path.join(dir, 'conc' + i + '.wall'), 'utf8'))
  if (wall > 8000) fail('3-job core ' + i + ' wall latency ' + wall + 'ms > 8000ms')
  let rss = null
  const timeFile = Path.join(dir, 'conc' + i + '.time')
  if (Fs.existsSync(timeFile)) {
    const t = Fs.readFileSync(timeFile, 'utf8')
    const rm = t.match(/Maximum resident set size \(kbytes\): (\d+)/)
    if (!rm) fail('3-job core ' + i + ' missing RSS')
    rss = Number(rm[1])
    if (rss > 65536) fail('3-job core ' + i + ' RSS ' + rss + 'KiB > 65536KiB')
  }
  metrics.push({ i, readyMs, wall, rss })
}
const p1 = Fs.readFileSync(Path.join(dir, 'conc1.ppm'))
for (const i of [ 2, 3 ]) {
  const p = Fs.readFileSync(Path.join(dir, 'conc' + i + '.ppm'))
  if (Buffer.compare(p1, p) !== 0) fail('3-job core PPM differs for job ' + i)
}
console.log('  m7t28 3-concurrent 1MiB core ready_ms=' +
  metrics.map(m => m.readyMs.toFixed(1)).join('/') +
  ' wall_ms=' + metrics.map(m => m.wall).join('/') +
  ' rss_kib=' + metrics.map(m => m.rss === null ? 'n/a' : m.rss).join('/') +
  ' PPM equality PASS')
NODE

# Service mode: tree-sitter async ready/stale/cancel/theme recolor.
"$GO_WRAPPER" --service socket --runtime-dir "$TMP/svc-runtime" \
  --work "$TMP/svc-work" --context-id ctx-syntax-host --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m6-row.events.jsonl" \
  >"$TMP/svc.out" 2>"$TMP/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TMP/svc-runtime/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T18 service exited early" >&2
    cat "$TMP/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TMP/svc-runtime/context.sock" ] || {
  echo "test: M7-T18 service socket did not appear" >&2
  cat "$TMP/svc.err" >&2 || true
  exit 1
}
SVC_TOKEN_VALUE=$(cat "$TMP/svc-runtime/token")

run_service() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$TMP/steps-$name"
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
    timeout 35 "$BIN" --socket "$TMP/svc-runtime/context.sock" \
    --token-file "$TMP/svc-runtime/token" --role edit --exit-after-ready \
    --width 800 --height 400 --script "$script" \
    --ppm-step-dir "$TMP/steps-$name" --ppm "$TMP/$name.ppm" "$@" \
    >"$TMP/$name.out" 2>"$TMP/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: M7-T18 service $name host exited $rc" >&2
    cat "$TMP/$name.out" "$TMP/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$TMP/$name.err" || {
    echo "test: M7-T18 service $name missing ready stage" >&2
    cat "$TMP/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name rejected script command" >&2
    grep 'script_step .*response_ok=0' "$TMP/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=service_wait_timeout' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name hit service wait timeout" >&2
    cat "$TMP/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=frame_wait_timeout' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name hit frame wait timeout" >&2
    exit 1
  fi
}

run_service_timed() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$TMP/steps-$name"
  set +e
  if [ -x /usr/bin/time ]; then
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY"       /usr/bin/time -v -o "$TMP/$name.time" \
      timeout 60 "$BIN" --socket "$TMP/svc-runtime/context.sock" \
      --token-file "$TMP/svc-runtime/token" --role edit --exit-after-ready \
      --width 800 --height 400 --script "$script" \
      --ppm-step-dir "$TMP/steps-$name" --ppm "$TMP/$name.ppm" "$@" \
      >"$TMP/$name.out" 2>"$TMP/$name.err"
  else
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
      timeout 60 "$BIN" --socket "$TMP/svc-runtime/context.sock" \
      --token-file "$TMP/svc-runtime/token" --role edit --exit-after-ready \
      --width 800 --height 400 --script "$script" \
      --ppm-step-dir "$TMP/steps-$name" --ppm "$TMP/$name.ppm" "$@" \
      >"$TMP/$name.out" 2>"$TMP/$name.err"
  fi
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: M7-T18 service $name host exited $rc" >&2
    cat "$TMP/$name.out" "$TMP/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$TMP/$name.err" || {
    echo "test: M7-T18 service $name missing ready stage" >&2
    cat "$TMP/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name rejected script command" >&2
    grep 'script_step .*response_ok=0' "$TMP/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=service_wait_timeout' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name hit service wait timeout" >&2
    cat "$TMP/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=frame_wait_timeout' "$TMP/$name.out"; then
    echo "test: M7-T18 service $name hit frame wait timeout" >&2
    exit 1
  fi
}

cat >"$TMP/theme.txt" <<'EOF'
open-file sample.go 4 1
command run syntax status
theme light
theme dark
EOF
run_service theme "$TMP/theme.txt"

cat >"$TMP/stale.txt" <<'EOF'
open-file big.go 1 1
text X
syntax-wait
command run syntax status
EOF
run_service stale "$TMP/stale.txt"

cat >"$TMP/cancel.txt" <<'EOF'
open-file big.go 1 1
syntax-cancel
syntax-wait
command run syntax status
EOF
run_service cancel "$TMP/cancel.txt"
run_service cancel-lex "$TMP/cancel.txt" --lexical-syntax

# Timeout/cancel forced fallback PPM equality against lexical baseline.
cat >"$TMP/timeout.txt" <<'EOF'
open-file timeout.go 1 1
syntax-wait
command run syntax status
EOF
run_service timeout "$TMP/timeout.txt" --syntax-timeout-ms 1
run_service timeout-lex "$TMP/timeout.txt" --lexical-syntax

# Code diff rows keep classic M7-T13 colors in both themes.
cat >"$TMP/code-diff.txt" <<'EOF'
focus ses_main
EOF
run_service code-diff-dark "$TMP/code-diff.txt" --theme dark
run_service code-diff-light "$TMP/code-diff.txt" --theme light

# Multi-document slots: cache retention across panes, bounded 4 slots + eviction.
cat >"$TMP/slots.txt" <<'EOF'
open-file sample.go 1 1
syntax-wait
open-file sample.c 1 1 split
syntax-wait
pane focus pane-0
syntax-wait
pane focus pane-1
syntax-wait
open-file sample.json 1 1
syntax-wait
open-file sample2.go 1 1
syntax-wait
open-file sample3.go 1 1
syntax-wait
command run syntax status
pane focus pane-0
pane close pane-1
EOF
run_service slots "$TMP/slots.txt"

cat >"$TMP/isolation.txt" <<'EOF'
open-file big.go 1 1
open-file sample.go 1 1
syntax-wait
command run syntax status
EOF
run_service isolation "$TMP/isolation.txt"

# Large-file service gate: 1MiB/20k legacy attach + double-open, windowed
# scroll/edit/save byte-exact, 10MiB/200k windowed frame/RSS.
cat >"$TMP/prep-big1.txt" <<'EOF'
open-file big1.go 19980 6
syntax-wait
EOF
run_service_timed prep-big1 "$TMP/prep-big1.txt" --windowed-view
run_service_timed legacy1-view "$TMP/empty.txt"

cat >"$TMP/legacy1-reopen.txt" <<'EOF'
open-file big1b.go 19980 6
syntax-wait
open-file sample.go 1 1
syntax-wait
open-file big1b.go 19980 6
syntax-wait
EOF
run_service_timed legacy1-reopen "$TMP/legacy1-reopen.txt"

cat >"$TMP/big1win.txt" <<'EOF'
open-file big1.go 19980 6
scroll 2
text X
save
syntax-wait
command run syntax status
EOF
run_service_timed big1win "$TMP/big1win.txt" --windowed-view

cat >"$TMP/prep-big10.txt" <<'EOF'
open-file big10.go 199990 6
scroll 2
syntax-wait
command run syntax status
EOF
run_service_timed prep-big10 "$TMP/prep-big10.txt" --windowed-view
run_service_timed big10-view "$TMP/empty.txt" --windowed-view

# New grammars through service legacy/windowed paths + status +
# theme recolor without reparse.
cat >"$TMP/newlangs.txt" <<'EOF'
open-file sample.sql 1 1
syntax-wait
command run syntax status
open-file sample.html 1 1
syntax-wait
open-file sample.xml 1 1
syntax-wait
open-file Makefile 1 1
syntax-wait
open-file CMakeLists.txt 1 1
syntax-wait
command run syntax status
EOF
run_service newlangs "$TMP/newlangs.txt"
run_service newlangs-win "$TMP/newlangs.txt" --windowed-view

cat >"$TMP/theme-sql.txt" <<'EOF'
open-file sample.sql 1 1
command run syntax status
theme light
theme dark
EOF
run_service theme-sql "$TMP/theme-sql.txt"

cat >"$TMP/dir-syntax.txt" <<'EOF'
open-dir .
command run syntax status
EOF
run_service dir-syntax "$TMP/dir-syntax.txt"

cat >"$TMP/ro-prep.txt" <<'EOF'
open-file sample.sql 1 1
syntax-wait
EOF
run_service ro-prep "$TMP/ro-prep.txt"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WL_DISPLAY" \
  timeout 35 "$BIN" --socket "$TMP/svc-runtime/context.sock" \
  --token-file "$TMP/svc-runtime/token" --role read-only --exit-after-ready \
  --width 800 --height 400 --ppm "$TMP/ro.ppm" \
  >"$TMP/ro.out" 2>"$TMP/ro.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T18 read-only service attach exited $rc" >&2
  cat "$TMP/ro.out" "$TMP/ro.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$TMP/ro.err" || {
  echo "test: M7-T18 read-only service attach missing stage ready" >&2
  cat "$TMP/ro.err" >&2 || true
  exit 1
}
if grep -q 'op "open-file"' "$TMP/ro.out" ||
   grep -q 'event=\["type"' "$TMP/ro.out"; then
  fail "read-only service attach sent an edit event"
fi


TMP="$TMP" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TMP
function fail(m) { console.error('test: M7-T18 ' + m); process.exit(1) }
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
  return { w, h, data }
}
function count(im, rgb) {
  let n = 0
  for (let i = 0; i < im.data.length; i += 3)
    if (im.data[i] === rgb[0] && im.data[i + 1] === rgb[1] &&
        im.data[i + 2] === rgb[2]) n++
  return n
}
function bufferInk(im) {
  let n = 0
  for (let y = 20; y < im.h; y++)
    for (let x = 0; x < im.w; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] !== 0 || im.data[i + 1] !== 43 || im.data[i + 2] !== 54) n++
    }
  return n
}
function readOut(name) { return Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8') }
function synLines(name) {
  return readOut(name).split('\n')
    .filter(l => l.startsWith('info host_syntax '))
    .map(l => {
      const f = {}
      for (const part of l.slice('info host_syntax '.length).split(' ')) {
        const i = part.indexOf('=')
        if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
      }
      return f
    })
}
function parseFields(line, prefix) {
  const f = {}
  for (const part of line.slice(prefix.length).split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
function metrics(name) {
  const err = Fs.readFileSync(Path.join(dir, name + '.err'), 'utf8')
  const sm = err.match(/^stage ready ms=([0-9.]+)/m)
  if (!sm) fail(name + ' missing stage ready')
  let rss = null
  const tf = Path.join(dir, name + '.time')
  if (Fs.existsSync(tf)) {
    const tm = Fs.readFileSync(tf, 'utf8').match(/Maximum resident set size \(kbytes\): (\d+)/)
    if (!tm) fail(name + ' missing RSS measurement')
    rss = Number(tm[1])
  }
  return { readyMs: Number(sm[1]), rss }
}
function requestLines(name) {
  return readOut(name).split('\n').filter(l => l.startsWith('info host_syntax_req '))
}
function expectNoStaleReady(out, oldRev) {
  const re = new RegExp('^info host_syntax .*engine=tree-sitter .*status=ready .*revision=' + oldRev + ' ', 'm')
  return !re.test(out)
}
{
  const out = readOut('theme')
  const reqs = out.split('\n').filter(l => l.startsWith('info host_syntax_req '))
  if (reqs.length !== 1) fail('theme switch resubmitted/reparsed: ' + reqs.length)
  const syn = synLines('theme')
  const light = syn.find(l => l.theme === 'light' && l.engine === 'tree-sitter' &&
                              l.parser === 'tree-sitter' &&
                              l.legacy_engine === 'syntax' &&
                              l.status === 'ready' && l.cache === 'hit' &&
                              l.scanned === '0' && l.fallback === '0' &&
                              l.revision === '1' && l.lang === 'go')
  if (!light) fail('theme light cache-hit recolor log missing: ' + JSON.stringify(syn))
  const dark = syn.find(l => l.theme === 'dark' && l.engine === 'tree-sitter' &&
                             l.status === 'ready' && l.cache === 'hit' &&
                             l.scanned === '0' && l.fallback === '0')
  if (!dark) fail('theme dark cache-hit revert log missing')
  const status = out.split('\n').find(l => l.startsWith('info host_syntax_status ') &&
    /engine=tree-sitter parser=tree-sitter legacy_engine=syntax status=ready reason=ok/.test(l))
  if (!status || !/revision=1 window=0:\d+ full_doc=1 fallback=0/.test(status))
    fail('syntax status missing engine/status/reason/revision/window/fallback')
  const steps = n => Path.join(dir, 'steps-theme',
    'step-' + String(n).padStart(2, '0') + '.ppm')
  const s2 = Fs.readFileSync(steps(2)), s3 = Fs.readFileSync(steps(3)),
        s4 = Fs.readFileSync(steps(4))
  if (Buffer.compare(s2, s3) === 0) fail('theme switch PPM unchanged')
  if (Buffer.compare(s2, s4) !== 0) fail('theme dark revert PPM differs')
  const im2 = readPPM(steps(2)), im3 = readPPM(steps(3))
  if (count(im2, [38, 139, 210]) <= 0) fail('dark step missing ts keyword')
  if (count(im3, [27, 110, 163]) <= 0) fail('light step missing ts keyword')
}
{
  for (const [ name, mode ] of [ [ 'newlangs', '1' ], [ 'newlangs-win', '0' ] ]) {
    const syn = synLines(name)
    const out = readOut(name)
    const reqs = requestLines(name)
    for (const [ file, lang ] of [
      [ 'sample.sql', 'sql' ], [ 'sample.html', 'html' ],
      [ 'sample.xml', 'xml' ], [ 'Makefile', 'make' ],
      [ 'CMakeLists.txt', 'cmake' ],
    ]) {
      const ready = syn.find(l => l.lang === lang &&
        l.engine === 'tree-sitter' && l.parser === 'tree-sitter' &&
        l.status === 'ready' && l.state === 'ok' &&
        l.fallback === '0' && Number(l.spans) > 0 &&
        l.full_doc === mode)
      if (!ready)
        fail(name + ' missing tree-sitter ready for ' + file + ': ' +
             JSON.stringify(syn))
      const req = reqs.find(l => l.includes('lang=' + lang + ' ') &&
                                 l.includes('full_doc=' + mode))
      if (!req) fail(name + ' missing request for ' + file + ': ' +
                     JSON.stringify(reqs))
    }
    const statuses = out.split('\n').filter(l => l.startsWith('info host_syntax_status '))
    if (!statuses.length ||
        !/lang=cmake .*engine=tree-sitter parser=tree-sitter legacy_engine=syntax status=ready reason=ok/.test(statuses[statuses.length - 1]))
      fail(name + ' final syntax status not tree-sitter cmake ready: ' +
           JSON.stringify(statuses))
  }
  {
    const out = readOut('theme-sql')
    const reqs = requestLines('theme-sql').filter(l => l.includes('lang=sql '))
    if (reqs.length !== 1) fail('theme-sql switch resubmitted: ' + reqs.length)
    const syn = synLines('theme-sql')
    const light = syn.find(l => l.lang === 'sql' && l.theme === 'light' &&
      l.engine === 'tree-sitter' && l.status === 'ready' &&
      l.cache === 'hit' && l.scanned === '0' && l.fallback === '0')
    if (!light) fail('theme-sql light cache-hit recolour missing: ' +
                     JSON.stringify(syn))
    const dark = syn.find(l => l.lang === 'sql' && l.theme === 'dark' &&
      l.engine === 'tree-sitter' && l.status === 'ready' &&
      l.cache === 'hit' && l.scanned === '0' && l.fallback === '0')
    if (!dark) fail('theme-sql dark cache-hit revert missing')
    const s2 = Fs.readFileSync(Path.join(dir, 'steps-theme-sql', 'step-02.ppm'))
    const s3 = Fs.readFileSync(Path.join(dir, 'steps-theme-sql', 'step-03.ppm'))
    const s4 = Fs.readFileSync(Path.join(dir, 'steps-theme-sql', 'step-04.ppm'))
    if (Buffer.compare(s2, s3) === 0) fail('theme-sql light PPM unchanged')
    if (Buffer.compare(s2, s4) !== 0) fail('theme-sql dark revert PPM differs')
  }
  {
    const lines = readOut('dir-syntax').split('\n')
    const dirStep = lines.findIndex(l => l.startsWith('info script_step ') &&
      /command=open-dir \. /.test(l))
    if (dirStep < 0) fail('Dir script step missing')
    if (lines.slice(dirStep).some(l => l.startsWith('info host_syntax_req ')))
      fail('Dir surface submitted a syntax request')
    if (!lines.some(l => l.startsWith('info script_step ') &&
          /command=command run syntax status .*response_ok=1/.test(l)))
      fail('Dir syntax status command failed')
    if (bufferInk(readPPM(Path.join(dir, 'dir-syntax.ppm'))) <= 0)
      fail('Dir syntax PPM has no ink')
  }
  {
    const out = readOut('ro')
    const syn = synLines('ro')
    if (!syn.some(l => l.lang === 'sql' && l.engine === 'tree-sitter' &&
      l.parser === 'tree-sitter' && l.status === 'ready' &&
      l.fallback === '0' && Number(l.spans) > 0))
      fail('read-only SQL view not tree-sitter ready: ' + JSON.stringify(syn))
    if (bufferInk(readPPM(Path.join(dir, 'ro.ppm'))) <= 0)
      fail('read-only SQL PPM has no ink')
  }
}
{
  const out = readOut('stale')
  const staleLines = out.split('\n').filter(l => l.startsWith('info host_syntax_stale '))
  const staleLine = staleLines.find(l => {
    const m = l.match(/old_revision=(\d+) new_revision=(\d+)/)
    return m && Number(m[2]) > Number(m[1])
  })
  if (!staleLine) fail('stale revision drop log missing')
  const m = staleLine.match(/old_revision=(\d+) new_revision=(\d+)/)
  const newRev = m[2]
  const oldRev = m[1]
  const syn = synLines('stale')
  const ready = syn.find(l => l.revision === newRev &&
                              l.engine === 'tree-sitter' &&
                              l.status === 'ready' && l.fallback === '0')
  if (!ready) fail('stale revision did not converge to ready rev' + newRev +
                   ': ' + JSON.stringify(syn))
  const tail = out.slice(out.indexOf(staleLine) + staleLine.length)
  if (!expectNoStaleReady(tail, oldRev))
    fail('stale revision ' + oldRev + ' ready painted after rev' + newRev)
  const status = out.split('\n').find(l => l.startsWith('info host_syntax_status ') &&
    /engine=tree-sitter .*status=ready/.test(l) && l.includes('revision=' + newRev + ' '))
  if (!status) fail('stale status rev' + newRev + ' missing')
}
{
  const out = readOut('cancel')
  const c = out.split('\n').find(l => l.startsWith('info host_syntax_cancel '))
  if (!c || !/ok=1 /.test(c)) fail('syntax cancel log missing')
  const syn = synLines('cancel')
  const cancelled = syn.find(l => l.engine === 'lexical' &&
                                  l.parser === 'lexical' &&
                                  l.legacy_engine === 'fallback' &&
                                  l.reason === 'cancelled' && l.fallback === '1')
  if (!cancelled) fail('cancelled fallback log missing: ' + JSON.stringify(syn))
  const status = out.split('\n').find(l => l.startsWith('info host_syntax_status ') &&
    /reason=cancelled/.test(l) && /cancels=[1-9]/.test(l))
  if (!status) fail('cancelled status/counter missing')
  const cancelPpm = Fs.readFileSync(Path.join(dir, 'cancel.ppm'))
  const basePpm = Fs.readFileSync(Path.join(dir, 'cancel-lex.ppm'))
  if (Buffer.compare(cancelPpm, basePpm) !== 0)
    fail('cancel fallback PPM differs from lexical baseline')
  const step2a = Fs.readFileSync(Path.join(dir, 'steps-cancel', 'step-02.ppm'))
  const step2b = Fs.readFileSync(Path.join(dir, 'steps-cancel-lex', 'step-02.ppm'))
  if (Buffer.compare(step2a, step2b) !== 0)
    fail('cancel fallback step PPM differs from lexical baseline')
}
{
  const out = readOut('timeout')
  const syn = synLines('timeout')
  const timeout = syn.find(l => l.engine === 'lexical' && l.parser === 'lexical' &&
                                l.status === 'fallback' &&
                                l.reason === 'parse_timeout' && l.fallback === '1')
  if (!timeout) fail('forced timeout fallback log missing: ' + JSON.stringify(syn))
  const lexOut = readOut('timeout-lex')
  const lexSyn = synLines('timeout-lex')
  if (!lexSyn.some(l => l.engine === 'lexical' && l.reason === 'lexical_baseline' &&
                        l.status === 'fallback' && l.fallback === '1'))
    fail('timeout lexical baseline log missing: ' + JSON.stringify(lexSyn))
  if (lexOut.split('\n').some(l => l.startsWith('info host_syntax_req ')))
    fail('lexical baseline unexpectedly submitted tree-sitter request')
  const tStatus = out.split('\n').find(l => l.startsWith('info host_syntax_status '))
  if (!tStatus || !/engine=lexical parser=lexical .*reason=parse_timeout/.test(tStatus))
    fail('timeout syntax status schema wrong: ' + tStatus)
  const lStatus = lexOut.split('\n').find(l => l.startsWith('info host_syntax_status '))
  if (!lStatus || !/flag=lexical-syntax .*engine=lexical parser=lexical .*reason=lexical_baseline/.test(lStatus))
    fail('lexical baseline syntax status schema wrong: ' + lStatus)
  const tPpm = Fs.readFileSync(Path.join(dir, 'timeout.ppm'))
  const lPpm = Fs.readFileSync(Path.join(dir, 'timeout-lex.ppm'))
  if (Buffer.compare(tPpm, lPpm) !== 0)
    fail('timeout fallback PPM differs from lexical baseline')
  for (const n of [ 1, 2, 3 ]) {
    const tp = Fs.readFileSync(Path.join(dir, 'steps-timeout',
      'step-' + String(n).padStart(2, '0') + '.ppm'))
    const lp = Fs.readFileSync(Path.join(dir, 'steps-timeout-lex',
      'step-' + String(n).padStart(2, '0') + '.ppm'))
    if (Buffer.compare(tp, lp) !== 0)
      fail('timeout fallback step ' + n + ' PPM differs from lexical baseline')
  }
}
for (const theme of [ 'dark', 'light' ]) {
  const name = 'code-diff-' + theme
  const syn = synLines(name)
  if (!syn.some(l => l.lang === 'diff' && l.state === 'ok' &&
                     l.engine === 'lexical' && l.parser === 'lexical' &&
                     l.legacy_engine === 'fallback' &&
                     l.status === 'fallback' && l.reason === 'lexical_fallback' &&
                     Number(l.spans) > 0))
    fail('Code diff classic lexical log missing for ' + theme)
  const im = readPPM(Path.join(dir, name + '.ppm'))
  const lim = im.h
  let add = 0, del = 0, hunk = 0
  for (let y = 0; y < lim; y++)
    for (let x = 0; x < im.w; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === 133 && im.data[i + 1] === 153 && im.data[i + 2] === 0) add++
      if (im.data[i] === 220 && im.data[i + 1] === 50 && im.data[i + 2] === 47) del++
      if (im.data[i] === 38 && im.data[i + 1] === 139 && im.data[i + 2] === 210) hunk++
    }
  if (add <= 0 || del <= 0 || hunk <= 0)
    fail('Code diff classic colors missing for ' + theme + ': ' +
         JSON.stringify({ add, del, hunk }))
}
{
  const out = readOut('slots')
  const lines = out.split('\n')
  const slotLines = lines.filter(l => l.startsWith('info host_syntax_slot '))
  const creates = slotLines.filter(l => / event=create /.test(l))
  const evicts = slotLines.filter(l => / event=evict /.test(l))
  const actives = slotLines.filter(l => / event=active /.test(l))
  if (creates.length !== 6) fail('slots create count ' + creates.length + ' != 6')
  if (evicts.length !== 2 || evicts.some(l => !/slots=4/.test(l)))
    fail('slots deterministic eviction missing: ' + JSON.stringify(evicts))
  if (actives.length < 6)
    fail('slots active switch logs missing: ' + actives.length)
  const docs = creates.map(l => (l.match(/doc=(\S+)/) || [])[1])
  const docCounts = docs.reduce((m, d) => { m[d] = (m[d] || 0) + 1; return m }, {})
  if (docs.some(d => !d) || Object.keys(docCounts).length !== 5)
    fail('slots doc keys wrong: ' + JSON.stringify(docs))
  const reqDocs = requestLines('slots').map(l => (l.match(/doc=(\S+)/) || [])[1])
  for (const [ d, n ] of Object.entries(docCounts)) {
    const rn = reqDocs.filter(x => x === d).length
    if (n === 1 && rn !== 1)
      fail('slots doc re-requested (cache not retained): ' + d + ' reqs=' + rn)
    if (n > 1 && rn !== n)
      fail('slots evicted doc did not re-request: ' + d + ' reqs=' + rn)
  }
  if (!Object.values(docCounts).some(n => n > 1))
    fail('slots never re-created an evicted doc')
  if (!synLines('slots').some(l => l.engine === 'tree-sitter' &&
                                   l.status === 'ready' && l.cache === 'hit' &&
                                   l.lang === 'go'))
    fail('slots cache-hit after pane switch missing')
  const activeDocs = actives.reduce((m, l) => {
    const d = (l.match(/doc=(\S+)/) || [])[1]
    m[d] = (m[d] || 0) + 1
    return m
  }, {})
  if (!Object.values(activeDocs).some(n => n >= 2))
    fail('slots did not revisit retained doc: ' + JSON.stringify(activeDocs))
  const status = lines.find(l => l.startsWith('info host_syntax_status '))
  if (!status || !/slots=4 active_docs=4 slot_creates=5 slot_evictions=1/.test(status))
    fail('slots status counters wrong: ' + status)
}
{
  const out = readOut('isolation')
  const syn = synLines('isolation')
  if (!syn.some(l => l.lang === 'go' && l.status === 'ready' &&
                     l.full_doc === '1' && l.revision === '1' &&
                     l.engine === 'tree-sitter'))
    fail('isolation active doc not ready: ' + JSON.stringify(syn))
  if (syn.some(l => l.full_doc === '0' && l.status === 'ready'))
    fail('isolation inactive background doc painted ready')
  if (out.split('\n').some(l => l.startsWith('info host_syntax_stale ')))
    fail('isolation cross-doc stale drop logged')
  const status = out.split('\n').find(l => l.startsWith('info host_syntax_status '))
  const ad = status && status.match(/active_docs=(\d+)/)
  if (!status || !/pending=0/.test(status) || !ad ||
      Number(ad[1]) < 2 || Number(ad[1]) > 4)
    fail('isolation status pending/active_docs wrong: ' + status)
}
{
  const big1 = metrics('prep-big1')
  const legacyView = metrics('legacy1-view')
  const big1win = metrics('big1win')
  const big10View = metrics('big10-view')
  if (legacyView.readyMs > 8000)
    fail('legacy 1MiB first-frame latency ' + legacyView.readyMs + 'ms > 8000ms')
  if (big1win.readyMs > 1500)
    fail('windowed 1MiB first-frame latency ' + big1win.readyMs + 'ms > 1500ms')
  if (big10View.readyMs > 1500)
    fail('windowed 10MiB first-frame latency ' + big10View.readyMs + 'ms > 1500ms')
  if (legacyView.rss !== null && legacyView.rss > 131072)
    fail('legacy 1MiB RSS ' + legacyView.rss + 'KiB > 131072KiB')
  if (big1win.rss !== null && big1win.rss > 65536)
    fail('windowed 1MiB RSS ' + big1win.rss + 'KiB > 65536KiB')
  if (big10View.rss !== null && big10View.rss > 65536)
    fail('windowed 10MiB RSS ' + big10View.rss + 'KiB > 65536KiB')
  if (big10View.rss !== null && legacyView.rss !== null &&
      big10View.rss >= legacyView.rss)
    fail('windowed 10MiB RSS ' + big10View.rss +
         'KiB >= legacy 1MiB RSS ' + legacyView.rss + 'KiB')
  for (const name of [ 'prep-big1', 'legacy1-view', 'legacy1-reopen',
                       'big1win', 'prep-big10', 'big10-view' ]) {
    const out = readOut(name)
    if (/^info warning=service_wait_timeout/m.test(out))
      fail(name + ' logged service_wait_timeout')
    if (inkCount(readPPM(Path.join(dir, name + '.ppm'))) <= 0)
      fail(name + ' PPM has no ink')
  }
  function inkCount(im) { return bufferInk(im) }
  for (const name of [ 'prep-big1', 'legacy1-view' ]) {
    const syn = synLines(name)
    if (!syn.some(l => l.engine === 'tree-sitter' && l.status === 'ready' &&
                       l.full_doc === '0' && l.root_error === '0' &&
                       Number(l.window.split(':')[0]) >= 19000))
      fail(name + ' missing global start_line windowed-ready log')
    const reqs = requestLines(name)
    if (!reqs.some(l => /window=(19\d{3}|2\d{4}):/.test(l) && /full_doc=0/.test(l)))
      fail(name + ' missing global start_line request')
  }
  for (const name of [ 'legacy1-reopen' ]) {
    const syn = synLines(name)
    if (!syn.some(l => l.engine === 'tree-sitter' && l.status === 'ready' &&
                       l.full_doc === '0' && l.root_error === '0'))
      fail(name + ' missing legacy ready log')
  }
  {
    const reqs = requestLines('legacy1-reopen')
    // No tab bar: panes use the full host content height (20 rows at
    // 800x400 after the service rows+1 compensation), so the large-file
    // window request carries 20 lines.
    const bigReqs = reqs.filter(l => /full_doc=0/.test(l) && /lines=20 /.test(l))
    if (bigReqs.length < 2)
      fail('legacy 1MiB double-open did not perform two large window requests')
  }
  {
    const out = readOut('big1win')
    const syn = synLines('big1win')
    if (!syn.some(l => l.root_error === '0' && l.status === 'ready' &&
                       l.engine === 'tree-sitter' &&
                       Number(l.window.split(':')[0]) >= 19000))
      fail('windowed 1MiB edit did not stay parse-clean ready')
    if (syn.some(l => l.status === 'ready' && l.root_error !== '0'))
      fail('windowed 1MiB parse became error after clean comment edit')
    const reqs = requestLines('big1win')
    const revs = new Set(reqs.map(l => (l.match(/revision=(\d+)/) || [])[1]))
    if (revs.size < 2)
      fail('windowed 1MiB scroll/edit did not change revision: ' + JSON.stringify([...revs]))
    if (!out.split('\n').some(l => l.startsWith('info host_syntax_stale ')))
      fail('windowed 1MiB edit/scroll stale revision invalidation log missing')
    const status = out.split('\n').find(l => l.startsWith('info host_syntax_status '))
    if (!status || !/engine=tree-sitter .*status=ready/.test(status) ||
        !/root_error=0/.test(status) || !/full_doc=0/.test(status))
      fail('windowed 1MiB status not parse-clean ready: ' + status)
    const base = Fs.readFileSync(Path.join(dir, 'big1.base'))
    const got = Fs.readFileSync(Path.join(dir, 'svc-work', 'big1.go'))
    if (got.length !== base.length + 1)
      fail('1MiB saved size ' + got.length + ' != ' + (base.length + 1))
    let i = 0
    while (i < base.length && got[i] === base[i]) i++
    if (got[i] !== 0x58)
      fail('1MiB edit did not insert X at first difference')
    if (Buffer.compare(got.subarray(i + 1), base.subarray(i)) !== 0)
      fail('1MiB saved bytes after insert not byte-exact')
    const before = base.subarray(0, i)
    let nl = 0, lineStart = 0
    for (let k = 0; k < before.length; k++) {
      if (before[k] === 10) { nl++; lineStart = k + 1 }
    }
    if (nl < 19900) fail('1MiB edit not in tail line ' + nl)
    const linePrefix = base.subarray(lineStart, lineStart + 2).toString('ascii')
    if (linePrefix !== '//')
      fail('1MiB edit not inside comment tail: ' + JSON.stringify(linePrefix))
  }
  {
    const syn = synLines('prep-big10')
    if (!syn.some(l => l.engine === 'tree-sitter' && l.status === 'ready' &&
                       l.root_error === '0' && l.full_doc === '0' &&
                       Number(l.window.split(':')[0]) >= 190000))
      fail('windowed 10MiB scroll/edit log missing global start_line ready')
    const reqs = requestLines('prep-big10')
    const revs = new Set(reqs.map(l => (l.match(/revision=(\d+)/) || [])[1]))
    if (revs.size < 2)
      fail('windowed 10MiB scroll did not change revision: ' + JSON.stringify([...revs]))
    const viewSyn = synLines('big10-view')
    if (!viewSyn.some(l => l.engine === 'tree-sitter' && l.status === 'ready' &&
                           l.root_error === '0' && l.full_doc === '0' &&
                           Number(l.window.split(':')[0]) >= 190000))
      fail('windowed 10MiB first-frame syntax log missing')
  }
  console.log('  m7t28 large service legacy1MiB ready=' + legacyView.readyMs.toFixed(1) +
    'ms rss=' + legacyView.rss + 'KiB windowed1MiB ready=' + big1win.readyMs.toFixed(1) +
    'ms rss=' + big1win.rss + 'KiB windowed10MiB ready=' + big10View.readyMs.toFixed(1) +
    'ms rss=' + big10View.rss + 'KiB PASS')
}
console.log('  m7t18 service async/stale/cancel/theme/timeout/slots/diff/large/status assertions PASS')
NODE

if grep -Fq "$SVC_TOKEN_VALUE" "$TMP"/*.out "$TMP"/*.err "$TMP/svc."* \
   "$TMP/svc-work"/* 2>/dev/null; then
  fail "capability token leaked into output/log/workspace"
fi

printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$TMP/quit.jsonl"
node "$AGENT_CLI" --socket "$TMP/svc-runtime/context.sock" \
  --token-file "$TMP/svc-runtime/token" --role command \
  --session ses_m7t18_quit <"$TMP/quit.jsonl" \
  >"$TMP/quit.out" 2>"$TMP/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || fail "service quit exit $rc"
[ ! -e "$TMP/svc-runtime/context.sock" ] && [ ! -e "$TMP/svc-runtime/token" ] ||
  fail "service cleanup incomplete"

echo "test: PASS M7-T18 tree-sitter host integration/fallback/window/stale/cancel/theme"
