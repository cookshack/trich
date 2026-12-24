#!/usr/bin/env bash
# M7-T26 production tree-sitter syntax library checks.
#
# Verifies pinned vendor files + SHA256SUMS, static archive contents (no shared
# tree-sitter), C API lifecycle/behavior tests, byte-identical span parity for
# Go/JSON/C against the untouched syntax-pilot engine + CLI harness (including
# M7-T25 fixtures), deterministic JS/Python/SQL/HTML/XML/Make/CMake fixture
# spans/SHA repeats,
# 1MB/10MB timing/RSS/worker checks, and the M7-T18 syntax acceptance
# gate/benchmarks (acceptance_check.sh).
set -euo pipefail
cd "$(dirname "$0")"

CC=${CC:-gcc}
OPT=${OPT:--O2}
if [ "${SYNTAX_CLEAN_BUILD:-0}" = "1" ]; then make -s clean; fi
make -s build/libtrich_syntax.a build/syntax_test

TMP=build/syntax-check
rm -rf "$TMP"
mkdir -p "$TMP/pilot"
LOG="$TMP/syntax_check.log"
: > "$LOG"

say() {
  printf '%s\n' "$*" | tee -a "$LOG"
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

say "syntax-check: pinned vendor"
test -f vendor/SHA256SUMS
# The M7-T17 runtime/Go/JSON/C pins stay byte-identical to syntax-pilot/vendor;
# JS/Python are production additions recorded in NOTICE.md + SHA256SUMS.
PILOT_PINS=0
while IFS= read -r f; do
  cmp -s "vendor/$f" "../syntax-pilot/vendor/$f" ||
    fail "pinned vendor file differs from syntax-pilot: $f"
  PILOT_PINS=$((PILOT_PINS + 1))
done < <(cd ../syntax-pilot/vendor && find . -type f ! -name SHA256SUMS | LC_ALL=C sort)
[ "$PILOT_PINS" -eq 109 ] || fail "expected 109 pilot vendor files, saw $PILOT_PINS"
for f in vendor/tree-sitter-javascript/LICENSE vendor/tree-sitter-javascript/grammar.js vendor/tree-sitter-javascript/queries/highlights.scm vendor/tree-sitter-javascript/src/grammar.json vendor/tree-sitter-javascript/src/parser.c vendor/tree-sitter-javascript/src/scanner.c vendor/tree-sitter-python/LICENSE vendor/tree-sitter-python/grammar.js vendor/tree-sitter-python/queries/highlights.scm vendor/tree-sitter-python/src/grammar.json vendor/tree-sitter-python/src/parser.c vendor/tree-sitter-python/src/scanner.c vendor/tree-sitter-sql/LICENSE vendor/tree-sitter-sql/grammar.js vendor/tree-sitter-sql/queries/highlights.scm vendor/tree-sitter-sql/src/grammar.json vendor/tree-sitter-sql/src/parser.c vendor/tree-sitter-sql/src/scanner.c vendor/tree-sitter-html/LICENSE vendor/tree-sitter-html/grammar.js vendor/tree-sitter-html/queries/highlights.scm vendor/tree-sitter-html/src/grammar.json vendor/tree-sitter-html/src/parser.c vendor/tree-sitter-html/src/scanner.c vendor/tree-sitter-html/src/tag.h vendor/tree-sitter-xml/LICENSE vendor/tree-sitter-xml/xml/grammar.js vendor/tree-sitter-xml/queries/xml/highlights.scm vendor/tree-sitter-xml/xml/src/grammar.json vendor/tree-sitter-xml/xml/src/parser.c vendor/tree-sitter-xml/xml/src/scanner.c vendor/tree-sitter-xml/common/scanner.h vendor/tree-sitter-make/LICENSE vendor/tree-sitter-make/grammar.js vendor/tree-sitter-make/queries/highlights.scm vendor/tree-sitter-make/src/grammar.json vendor/tree-sitter-make/src/parser.c vendor/tree-sitter-cmake/LICENSE vendor/tree-sitter-cmake/grammar.js vendor/tree-sitter-cmake/queries/highlights.scm vendor/tree-sitter-cmake/src/grammar.json vendor/tree-sitter-cmake/src/parser.c vendor/tree-sitter-cmake/src/scanner.c vendor/tree-sitter-css/LICENSE vendor/tree-sitter-css/grammar.js vendor/tree-sitter-css/queries/highlights.scm vendor/tree-sitter-css/src/grammar.json vendor/tree-sitter-css/src/parser.c vendor/tree-sitter-css/src/scanner.c; do
  test -f "$f" || fail "missing vendored grammar file: $f"
done
for name in tree-sitter-javascript tree-sitter-python tree-sitter-sql tree-sitter-html tree-sitter-xml tree-sitter-make tree-sitter-cmake tree-sitter-css; do
  grep -q "$name" NOTICE.md ||
    fail "NOTICE.md missing $name provenance"
done
VENDOR_FILES=$(find vendor -type f ! -name SHA256SUMS | wc -l)
[ "$VENDOR_FILES" -eq 183 ] || fail "expected 183 vendored files, saw $VENDOR_FILES"
(cd . && sha256sum -c vendor/SHA256SUMS >/dev/null) ||
  fail "vendor/SHA256SUMS verification failed"
say "vendor: PASS (runtime/Go/JSON/C byte-identical to syntax-pilot; JS/Python/SQL/HTML/XML/Make/CMake/CSS pinned; files=183; sha256sum -c OK)"

say "syntax-check: static archive"
test -f build/libtrich_syntax.a
for obj in tree-sitter.o go_parser.o json_parser.o c_parser.o js_parser.o js_scanner.o py_parser.o py_scanner.o sql_parser.o sql_scanner.o html_parser.o html_scanner.o xml_parser.o xml_scanner.o make_parser.o cmake_parser.o cmake_scanner.o css_parser.o css_scanner.o trich_syntax.o host_bridge.o; do
  ar t build/libtrich_syntax.a | grep -qx "$obj" || fail "archive missing $obj"
done
ARCHIVE_COUNT=$(ar t build/libtrich_syntax.a | wc -l)
[ "$ARCHIVE_COUNT" -eq 21 ] || fail "archive has $ARCHIVE_COUNT objects, expected 21"
say "static-lib: build/libtrich_syntax.a objects=$(ar t build/libtrich_syntax.a | tr '\n' ' ')"
if ldd build/syntax_test 2>/dev/null | grep -qi 'tree-sitter'; then
  fail "syntax_test links a shared tree-sitter library"
fi
ldd build/syntax_test 2>/dev/null | tee -a "$LOG"
say "static-lib: syntax_test links no shared tree-sitter"

say "syntax-check: self-tests"
./build/syntax_test | tee -a "$LOG"

say "syntax-check: pilot oracle build (out-of-tree, pilot sources untouched)"
python3 ../syntax-pilot/gen_queries.py ../syntax-pilot/vendor \
  ../syntax-pilot/queries "$TMP/pilot/queries_gen.h"
PILOT_CFLAGS="-std=c11 -Wall -Wextra -Wno-unused-parameter -Wno-unused-variable"
PILOT_CFLAGS="$PILOT_CFLAGS -Wno-unused-but-set-variable -Wno-unused-function $OPT"
PILOT_DEFS="-DPILOT_HAVE_GO -DPILOT_HAVE_JSON -DPILOT_HAVE_C"
$CC $PILOT_CFLAGS $PILOT_DEFS -I"$TMP/pilot" -I../syntax-pilot/vendor/tree-sitter/include \
  -I../syntax-pilot/engine -c ../syntax-pilot/engine/trich_syntax.c \
  -o "$TMP/pilot/trich_syntax.o"
$CC $PILOT_CFLAGS $PILOT_DEFS -I"$TMP/pilot" -I../syntax-pilot/vendor/tree-sitter/include \
  -I../syntax-pilot/engine -c ../syntax-pilot/engine/engine_test.c \
  -o "$TMP/pilot/engine_test.o"
$CC $PILOT_CFLAGS $PILOT_DEFS -I"$TMP/pilot" -I../syntax-pilot/vendor/tree-sitter/include \
  -c ../syntax-pilot/harness/syntax_pilot.c -o "$TMP/pilot/syntax_pilot.o"
$CC $PILOT_CFLAGS "$TMP/pilot/engine_test.o" "$TMP/pilot/trich_syntax.o" \
  build/tree-sitter.o build/go_parser.o build/json_parser.o build/c_parser.o \
  -lpthread -o "$TMP/pilot/pilot_engine_test"
$CC $PILOT_CFLAGS "$TMP/pilot/syntax_pilot.o" \
  build/tree-sitter.o build/go_parser.o build/json_parser.o build/c_parser.o \
  -o "$TMP/pilot/pilot_syntax_pilot"
say "pilot oracle: built $TMP/pilot/pilot_engine_test + pilot_syntax_pilot"

python3 - <<'PY'
import random
from pathlib import Path

tmp = Path('build/syntax-check')
(tmp / 'crlf.go').write_bytes(b'package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n')
(tmp / 'empty.go').write_bytes(b'')
(tmp / 'newlines.go').write_bytes(b'\n\n')
(tmp / 'invalid_utf8.go').write_bytes(
    b'package main\n\n// \xff\xfe\x80 invalid \xc3\x28\nvar s = "ok \xff"\nfunc f() {}\n'
)
(tmp / 'longline.go').write_bytes(
    b'package main\nvar s = "' + b'a' * 20000 + b'"\n'
)
rng = random.Random(20261220)
(tmp / 'random.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
data = Path('fixtures/multiline.go').read_bytes()
i = data.index('é'.encode('utf-8'))
(tmp / 'utf8_index.txt').write_text(str(i))
PY
UTF8_I=$(cat "$TMP/utf8_index.txt")

say "syntax-check: span parity vs pilot engine + CLI harness"
check_parity() {
  local name=$1
  local lang=$2
  local file=$3
  shift 3
  ./build/syntax_test --dump-spans "$file" "$lang" "$@" > "$TMP/engine.spans"
  "$TMP/pilot/pilot_engine_test" --dump-spans "$file" "$lang" "$@" > "$TMP/pilot_engine.spans"
  if [ "$#" -ge 2 ]; then
    "$TMP/pilot/pilot_syntax_pilot" --lang "$lang" --spans --range "$1:$2" "$file" \
      > "$TMP/harness.spans"
  else
    "$TMP/pilot/pilot_syntax_pilot" --lang "$lang" --spans "$file" > "$TMP/harness.spans"
  fi
  if ! cmp -s "$TMP/pilot_engine.spans" "$TMP/engine.spans"; then
    echo "FAIL parity vs pilot engine: $name" >&2
    diff -u "$TMP/pilot_engine.spans" "$TMP/engine.spans" | head -40 >&2
    exit 1
  fi
  if ! cmp -s "$TMP/harness.spans" "$TMP/engine.spans"; then
    echo "FAIL parity vs pilot harness: $name" >&2
    diff -u "$TMP/harness.spans" "$TMP/engine.spans" | head -40 >&2
    exit 1
  fi
  say "parity: PASS $name ($(wc -l < "$TMP/engine.spans") spans; pilot engine + harness)"
}

check_parity small_go go fixtures/small.go
check_parity small_json json fixtures/small.json
check_parity small_c c fixtures/c_small.c
check_parity m7t25_go go fixtures/m7t25_go.go
check_parity m7t25_c c fixtures/m7t25_c.c
check_parity multiline go fixtures/multiline.go
check_parity broken_unterminated_string go fixtures/broken_unterminated_string.go
check_parity broken_unterminated_comment go fixtures/broken_unterminated_comment.go
check_parity broken_missing_brace go fixtures/broken_missing_brace.go
check_parity crlf go "$TMP/crlf.go"
check_parity invalid_utf8 go "$TMP/invalid_utf8.go"
check_parity empty go "$TMP/empty.go"
check_parity newlines go "$TMP/newlines.go"
check_parity longline go "$TMP/longline.go"
check_parity random_4kb go "$TMP/random.bin"
check_parity range_small go fixtures/small.go 20 80
check_parity range_utf8 go fixtures/multiline.go "$UTF8_I" "$((UTF8_I + 2))"
check_parity range_m7t25_go go fixtures/m7t25_go.go 0 80

say "syntax-check: deterministic SHA-256 repeats"
check_sha() {
  local name=$1
  local lang=$2
  local file=$3
  local args=("${@:4}")
  ./build/syntax_test --dump-spans "$file" "$lang" "${args[@]}" > "$TMP/sha1.out"
  ./build/syntax_test --dump-spans "$file" "$lang" "${args[@]}" > "$TMP/sha2.out"
  if ! cmp -s "$TMP/sha1.out" "$TMP/sha2.out"; then
    fail "sha repeat: $name"
  fi
  local h
  h=$(sha256sum "$TMP/sha1.out" | awk '{print $1}')
  say "sha256: $h $name"
}

check_sha small_go go fixtures/small.go
check_sha small_json json fixtures/small.json
check_sha small_c c fixtures/c_small.c
check_sha small_js js fixtures/small.js
check_sha small_jsx js fixtures/small.jsx
check_sha small_py py fixtures/small.py
check_sha small_sql sql fixtures/small.sql
check_sha small_html html fixtures/small.html
check_sha small_xml xml fixtures/small.xml
check_sha small_make make fixtures/Makefile
check_sha small_cmake cmake fixtures/CMakeLists.txt
check_sha small_css css fixtures/small.css
check_sha broken_sql sql fixtures/broken_sql.sql
check_sha broken_html html fixtures/broken_html.html
check_sha broken_xml xml fixtures/broken_xml.xml
check_sha broken_make make fixtures/broken_make.mk
check_sha broken_cmake cmake fixtures/broken_cmake.cmake
check_sha broken_css css fixtures/broken_css.css
check_sha auto_makefile auto fixtures/Makefile
check_sha auto_cmakelists auto fixtures/CMakeLists.txt
check_sha auto_sql auto fixtures/small.sql
check_sha auto_css auto fixtures/small.css
check_sha m7t25_go go fixtures/m7t25_go.go
check_sha m7t25_c c fixtures/m7t25_c.c
check_sha m7t25_js js fixtures/m7t25_js.js
check_sha m7t25_py py fixtures/m7t25_py.py
check_sha broken_js js fixtures/broken_js.js
check_sha broken_py py fixtures/broken_py.py
check_sha multiline go fixtures/multiline.go
check_sha broken_unterminated_string go fixtures/broken_unterminated_string.go
check_sha broken_unterminated_comment go fixtures/broken_unterminated_comment.go
check_sha broken_missing_brace go fixtures/broken_missing_brace.go
check_sha crlf go "$TMP/crlf.go"
check_sha invalid_utf8 go "$TMP/invalid_utf8.go"
check_sha random_4kb go "$TMP/random.bin"
check_sha range_small go fixtures/small.go 20 80
check_sha range_utf8 go fixtures/multiline.go "$UTF8_I" "$((UTF8_I + 2))"

say "syntax-check: 1MB/10MB timing/RSS + worker cancel/timeout"
./build/syntax_test --bench | tee -a "$LOG"

say "syntax-check: host bridge (M7-T27)"
./host_bridge_check.sh | tee -a "$LOG"

say "syntax-check: M7-T18 syntax acceptance gate"
./acceptance_check.sh | tee -a "$LOG"

say "syntax-check: PASS"
