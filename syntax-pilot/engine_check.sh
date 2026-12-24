#!/usr/bin/env bash
# M7-T21 reusable tree-sitter engine adapter checks (pilot).
set -euo pipefail
cd "$(dirname "$0")"

if [ "${ENGINE_CLEAN_BUILD:-0}" = "1" ]; then
  make -s clean
fi
make -s build/syntax-pilot build/libtrich_syntax.a build/engine_test

TMP=build/engine-check
rm -rf "$TMP"
mkdir -p "$TMP"
LOG="$TMP/engine_check.log"
: > "$LOG"

say() {
  printf '%s\n' "$*" | tee -a "$LOG"
}

say "engine-check: build"
test -f build/libtrich_syntax.a
ar t build/libtrich_syntax.a | grep -qx 'trich_syntax.o'
say "static-lib: build/libtrich_syntax.a objects=$(ar t build/libtrich_syntax.a | tr '\n' ' ')"
if ldd build/engine_test 2>/dev/null | grep -qi 'tree-sitter'; then
  echo "FAIL: engine_test links a shared tree-sitter library" >&2
  exit 1
fi

python3 - <<'PY'
import random
from pathlib import Path

tmp = Path('build/engine-check')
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

say "engine-check: self-tests"
./build/engine_test | tee -a "$LOG"

say "engine-check: harness span parity"
check_parity() {
  local name=$1
  local lang=$2
  local file=$3
  shift 3
  ./build/engine_test --dump-spans "$file" "$lang" "$@" > "$TMP/engine.spans"
  if [ "$#" -ge 2 ]; then
    ./build/syntax-pilot --lang "$lang" --spans --range "$1:$2" "$file" > "$TMP/harness.spans"
  else
    ./build/syntax-pilot --lang "$lang" --spans "$file" > "$TMP/harness.spans"
  fi
  if ! diff -q "$TMP/harness.spans" "$TMP/engine.spans" >/dev/null; then
    echo "FAIL parity: $name" >&2
    diff -u "$TMP/harness.spans" "$TMP/engine.spans" | head -40 >&2
    exit 1
  fi
  say "parity: PASS $name ($(wc -l < "$TMP/engine.spans") spans)"
}

check_parity small_go go fixtures/small.go
check_parity small_json json fixtures/small.json
check_parity small_c c fixtures/c_small.c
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

say "engine-check: deterministic SHA-256 repeats"
check_sha() {
  local name=$1
  local lang=$2
  local file=$3
  local args=("${@:4}")
  ./build/engine_test --dump-spans "$file" "$lang" "${args[@]}" > "$TMP/sha1.out"
  ./build/engine_test --dump-spans "$file" "$lang" "${args[@]}" > "$TMP/sha2.out"
  if ! cmp -s "$TMP/sha1.out" "$TMP/sha2.out"; then
    echo "FAIL sha repeat: $name" >&2
    exit 1
  fi
  local h
  h=$(sha256sum "$TMP/sha1.out" | awk '{print $1}')
  say "sha256: $h $name"
}

check_sha small_go go fixtures/small.go
check_sha small_json json fixtures/small.json
check_sha small_c c fixtures/c_small.c
check_sha multiline go fixtures/multiline.go
check_sha crlf go "$TMP/crlf.go"
check_sha invalid_utf8 go "$TMP/invalid_utf8.go"
check_sha random_4kb go "$TMP/random.bin"
check_sha range_small go fixtures/small.go 20 80
check_sha range_utf8 go fixtures/multiline.go "$UTF8_I" "$((UTF8_I + 2))"

say "engine-check: 1MB/10MB timing/RSS + worker cancel/timeout"
./build/engine_test --bench | tee -a "$LOG"

say "engine-check: PASS"
cp "$LOG" results/engine.txt
