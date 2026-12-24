#!/usr/bin/env bash
# M7-T18 syntax acceptance gate (run standalone or from syntax_check.sh).
#
# Uses only the production build/libtrich_syntax.a + public host_bridge.h /
# engine/trich_syntax.h API. Covers the syntax matrix (Go/JSON/C/JS/Python +
# SQL/HTML/XML/Make/CMake valid and broken, unterminated, random, invalid
# UTF-8, CRLF, long line), deterministic spans
# and SHA-256 repeats, stale revision drop, rapid-edit coalescing, timeout,
# cancel and destroy safety, palette dark/light parity/contrast and
# theme-independent spans, fallback zero-span behavior, 1MB/10MB windowed
# latency/RSS/no synchronous full parse, clean/incremental build and library
# size, and lifecycle RSS stability.
set -euo pipefail
cd "$(dirname "$0")"

OPT=${OPT:--O2}
CLEAN_MAX_S=${ACCEPT_CLEAN_BUILD_MAX_S:-30}
CLEAN_MAX_RSS_KB=${ACCEPT_CLEAN_BUILD_MAX_RSS_KB:-327680}
INCR_MAX_S=${ACCEPT_INCREMENTAL_MAX_S:-4}
NOOP_MAX_S=${ACCEPT_NOOP_MAX_S:-2}
# Measured 5,160,624 B with SQL/HTML/XML/Make/CMake; ~7.0 MB cap (~35% headroom).
LIB_MAX_BYTES=${ACCEPT_LIB_MAX_BYTES:-7000000}

TMP=build/acceptance-check
rm -rf "$TMP"
mkdir -p "$TMP"
LOG="$TMP/acceptance_check.log"
: > "$LOG"

say() {
  printf '%s\n' "$*" | tee -a "$LOG"
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

le() {
  awk -v v="$1" -v lim="$2" 'BEGIN { exit (v + 0 <= lim + 0) ? 0 : 1 }'
}

run_timed() {
  local tf=$1
  shift
  /usr/bin/time -f '%e %U %S %M' -o "$tf" "$@"
}

say "acceptance-check: build library + acceptance binary"
make -s -j1 OPT="$OPT" build/libtrich_syntax.a build/acceptance_test

say "acceptance-check: archive/link"
for obj in tree-sitter.o go_parser.o json_parser.o c_parser.o \
  js_parser.o js_scanner.o py_parser.o py_scanner.o sql_parser.o sql_scanner.o \
  html_parser.o html_scanner.o xml_parser.o xml_scanner.o make_parser.o \
  cmake_parser.o cmake_scanner.o css_parser.o css_scanner.o trich_syntax.o \
  host_bridge.o; do
  ar t build/libtrich_syntax.a | grep -qx "$obj" || fail "archive missing $obj"
done
ARCHIVE_COUNT=$(ar t build/libtrich_syntax.a | wc -l)
[ "$ARCHIVE_COUNT" -eq 21 ] || fail "archive has $ARCHIVE_COUNT objects, expected 21"
if ldd build/acceptance_test 2>/dev/null | grep -qi 'tree-sitter'; then
  fail "acceptance_test links a shared tree-sitter library"
fi
say "archive: objects=$(ar t build/libtrich_syntax.a | tr '\n' ' ') acceptance_test links no shared tree-sitter"

say "acceptance-check: clean/incremental build + library size"
CLEAN_SRC="$TMP/clean-src"
mkdir -p "$CLEAN_SRC"
cp -a Makefile gen_queries.py engine host_bridge.c host_bridge.h palette queries vendor \
  "$CLEAN_SRC/"
run_timed "$TMP/clean.time" make -s -C "$CLEAN_SRC" -j1 OPT="$OPT" \
  build/libtrich_syntax.a
read -r CLEAN_WALL CLEAN_USER CLEAN_SYS CLEAN_MAXRSS < "$TMP/clean.time"
CLEAN_CPU=$(awk -v u="$CLEAN_USER" -v s="$CLEAN_SYS" \
  'BEGIN { printf "%.2f", u + s }')
le "$CLEAN_CPU" "$CLEAN_MAX_S" ||
  fail "clean build cpu ${CLEAN_CPU}s (wall ${CLEAN_WALL}s) > ${CLEAN_MAX_S}s budget"
le "$CLEAN_MAXRSS" "$CLEAN_MAX_RSS_KB" ||
  fail "clean build maxrss ${CLEAN_MAXRSS} KiB > ${CLEAN_MAX_RSS_KB} KiB budget"
LIB_BYTES=$(stat -c %s "$CLEAN_SRC/build/libtrich_syntax.a")
MAIN_LIB_BYTES=$(stat -c %s build/libtrich_syntax.a)
[ "$LIB_BYTES" -gt 0 ] || fail "clean library is empty"
[ "$LIB_BYTES" -le "$LIB_MAX_BYTES" ] ||
  fail "library ${LIB_BYTES} B > ${LIB_MAX_BYTES} B budget"
[ "$MAIN_LIB_BYTES" -eq "$LIB_BYTES" ] ||
  fail "working library ${MAIN_LIB_BYTES} B != clean library ${LIB_BYTES} B"

touch "$CLEAN_SRC/host_bridge.c"
run_timed "$TMP/incr.time" make -s -C "$CLEAN_SRC" -j1 OPT="$OPT" \
  build/libtrich_syntax.a
read -r INCR_WALL INCR_USER INCR_SYS INCR_MAXRSS < "$TMP/incr.time"
INCR_CPU=$(awk -v u="$INCR_USER" -v s="$INCR_SYS" \
  'BEGIN { printf "%.2f", u + s }')
le "$INCR_CPU" "$INCR_MAX_S" ||
  fail "incremental build cpu ${INCR_CPU}s (wall ${INCR_WALL}s) > ${INCR_MAX_S}s budget"

run_timed "$TMP/noop.time" make -s -C "$CLEAN_SRC" -j1 OPT="$OPT" \
  build/libtrich_syntax.a
read -r NOOP_WALL NOOP_USER NOOP_SYS NOOP_MAXRSS < "$TMP/noop.time"
NOOP_CPU=$(awk -v u="$NOOP_USER" -v s="$NOOP_SYS" \
  'BEGIN { printf "%.2f", u + s }')
le "$NOOP_CPU" "$NOOP_MAX_S" ||
  fail "no-op incremental cpu ${NOOP_CPU}s (wall ${NOOP_WALL}s) > ${NOOP_MAX_S}s budget"
say "build: clean wall=${CLEAN_WALL}s cpu=${CLEAN_CPU}s user=${CLEAN_USER}s sys=${CLEAN_SYS}s maxrss=${CLEAN_MAXRSS}KiB incremental_wall=${INCR_WALL}s incremental_cpu=${INCR_CPU}s noop_wall=${NOOP_WALL}s noop_cpu=${NOOP_CPU}s lib_bytes=${LIB_BYTES} budgets clean_cpu<=${CLEAN_MAX_S}s rss<=${CLEAN_MAX_RSS_KB}KiB incr_cpu<=${INCR_MAX_S}s noop_cpu<=${NOOP_MAX_S}s lib<=${LIB_MAX_BYTES}B PASS"

say "acceptance-check: palette JSON/C parity + contrast"
./build/acceptance_test --palette > "$TMP/palette_c.txt"
./build/acceptance_test --palette-ui > "$TMP/palette_ui_c.txt"
python3 palette/check_palette.py "$TMP/palette_c.txt" \
  "$TMP/palette_ui_c.txt" palette | tee -a "$LOG"

say "acceptance-check: deterministic spans/SHA repeats"
./build/acceptance_test --dump-matrix > "$TMP/matrix1.out"
./build/acceptance_test --dump-matrix > "$TMP/matrix2.out"
if ! cmp -s "$TMP/matrix1.out" "$TMP/matrix2.out"; then
  fail "deterministic span matrix repeat differs"
fi
MATRIX_SHA=$(sha256sum "$TMP/matrix1.out" | awk '{print $1}')
MATRIX_CASES=$(grep -c '^case=' "$TMP/matrix1.out" || true)
MATRIX_SPANS=$(awk '$1 == "span" { n++ } END { print n + 0 }' "$TMP/matrix1.out")
[ "$MATRIX_CASES" -gt 0 ] || fail "matrix dump has no cases"
say "sha256: $MATRIX_SHA matrix cases=$MATRIX_CASES spans=$MATRIX_SPANS repeats=2 PASS"

say "acceptance-check: functional acceptance + benchmarks"
./build/acceptance_test | tee -a "$LOG"

say "acceptance-check: PASS"
