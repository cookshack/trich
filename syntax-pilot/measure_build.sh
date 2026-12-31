#!/usr/bin/env bash
# M7-T17 build/size measurement script (forces clean/incremental compiles).
set -euo pipefail
cd "$(dirname "$0")"
OUT=results/build.txt
TMP=$(mktemp)
trap 'rm -f "$TMP"' EXIT
mkdir -p results
: > "$OUT"

measured() {
  local label=$1
  shift
  /usr/bin/time -f '%e %U %S %M' -o "$TMP" "$@" > /dev/null 2>&1
  local wall user sys rss
  read -r wall user sys rss < "$TMP"
  printf '%-32s wall=%ss user=%ss sys=%ss maxrss_kb=%s\n' "$label" "$wall" "$user" "$sys" "$rss" | tee -a "$OUT"
}

echo "# M7-T17 build measurements ($(uname -srm), $(gcc --version | head -1), 8 CPUs)" >> "$OUT"
echo "# date: $(date -u +%Y-%m-%dT%H:%M:%SZ), CC=gcc, -j1" >> "$OUT"

echo "## -O2 per-component compile (each target from clean tree)" | tee -a "$OUT"
make -s clean
for t in build/tree-sitter.o build/go_parser.o build/json_parser.o build/c_parser.o build/syntax_pilot.o; do
  measured "O2 $t" make -s OPT=-O2 "$t"
done
measured "O2 link build/syntax-pilot" make -s OPT=-O2 build/syntax-pilot
ls -l build/*.o build/syntax-pilot | tee -a "$OUT"
size build/syntax-pilot | tee -a "$OUT"

echo "## -O2 clean full build" | tee -a "$OUT"
make -s clean
measured "O2 clean full build" make -s -j1 OPT=-O2

echo "## -O2 incremental (touch file, make -j1, relink)" | tee -a "$OUT"
touch harness/syntax_pilot.c
measured "O2 incremental harness" make -s -j1 OPT=-O2
touch ../syntax/vendor/tree-sitter/src/lib.c
measured "O2 incremental runtime" make -s -j1 OPT=-O2
touch ../syntax/vendor/tree-sitter-go/src/parser.c
measured "O2 incremental go grammar" make -s -j1 OPT=-O2
touch ../syntax/vendor/tree-sitter-json/src/parser.c
measured "O2 incremental json grammar" make -s -j1 OPT=-O2
touch ../syntax/vendor/tree-sitter-c/src/parser.c
measured "O2 incremental c grammar" make -s -j1 OPT=-O2

echo "## -O0 clean full build + incremental harness" | tee -a "$OUT"
make -s clean
measured "O0 clean full build" make -s -j1 OPT=-O0
ls -l build/*.o build/syntax-pilot | tee -a "$OUT"
size build/syntax-pilot | tee -a "$OUT"
touch harness/syntax_pilot.c
measured "O0 incremental harness" make -s -j1 OPT=-O0

echo "## restored -O2 clean full build" | tee -a "$OUT"
make -s clean
measured "O2 clean full build (final)" make -s -j1 OPT=-O2
ls -l build/*.o build/syntax-pilot | tee -a "$OUT"
size build/syntax-pilot | tee -a "$OUT"
