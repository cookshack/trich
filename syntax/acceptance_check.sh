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
cp -a Makefile gen_queries.py engine host_bridge.c host_bridge.h queries vendor \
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
python3 - "$TMP/palette_c.txt" <<'PY' | tee -a "$LOG"
import json
import math
import sys
from itertools import combinations
from pathlib import Path

c_path = Path(sys.argv[1])
data = json.loads(Path('palette/solarized_tokens.json').read_text(encoding='utf-8'))
classes = data['classes']
c_bg = {}
c_extra = {}
c_classes = {}
for raw in c_path.read_text(encoding='utf-8').splitlines():
    parts = raw.split()
    if len(parts) == 3 and parts[1] in ('bg', 'extra'):
        theme, kind, color = parts
        (c_bg if kind == 'bg' else c_extra).setdefault(theme, []).append(color)
    elif len(parts) == 4 and parts[0] in ('dark', 'light'):
        theme, cls, color, flag = parts
        assert flag.startswith('italic='), raw
        c_classes.setdefault(theme, {})[cls] = (color, int(flag.split('=', 1)[1]))

def parse_hex(h):
    assert isinstance(h, str) and len(h) == 7 and h[0] == '#', h
    return tuple(int(h[i:i + 2], 16) for i in (1, 3, 5))

def lum(rgb):
    def ch(v):
        c = v / 255.0
        return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4
    r, g, b = rgb
    return 0.2126 * ch(r) + 0.7152 * ch(g) + 0.0722 * ch(b)

def contrast(a, b):
    la, lb = lum(a), lum(b)
    hi, lo = max(la, lb), min(la, lb)
    return (hi + 0.05) / (lo + 0.05)

def dist(a, b):
    return math.sqrt(sum((x - y) ** 2 for x, y in zip(a, b)))

threshold = data['threshold_normal']
min_dist = data['min_rgb_distance']
errors = []
min_contrast = {'dark': 99.0, 'light': 99.0}
min_distance = {'dark': 999.0, 'light': 999.0}
for theme in ('dark', 'light'):
    spec = data['backgrounds'][theme]
    if c_bg.get(theme, []) != [spec['primary']]:
        errors.append(f'{theme} C primary background mismatch: {c_bg.get(theme)}')
    if c_extra.get(theme, []) != spec.get('extra', []):
        errors.append(f'{theme} C extra background mismatch: {c_extra.get(theme)}')
    got = c_classes.get(theme, {})
    if list(got.keys()) != classes:
        errors.append(f'{theme} C classes order/set mismatch: {list(got.keys())}')
        continue
    bgs = [parse_hex(spec['primary'])] + [parse_hex(x) for x in spec.get('extra', [])]
    seen = {}
    rgb_rows = []
    for cls in classes:
        spec_cls = data['themes'][theme][cls]
        exp_color = spec_cls['color']
        exp_italic = 1 if 'italic' in spec_cls.get('style', 'normal') else 0
        color, italic = got[cls]
        if color != exp_color:
            errors.append(f'{theme}.{cls} color C={color} JSON={exp_color}')
        if italic != exp_italic:
            errors.append(f'{theme}.{cls} italic C={italic} JSON={exp_italic}')
        rgb = parse_hex(color)
        if color in seen:
            errors.append(f'{theme}: duplicate color {color} ({seen[color]}, {cls})')
        seen[color] = cls
        for bg in bgs:
            ratio = contrast(rgb, bg)
            min_contrast[theme] = min(min_contrast[theme], ratio)
            if ratio < threshold:
                errors.append(f'{theme}.{cls} contrast {ratio:.2f} < {threshold}')
        rgb_rows.append((cls, color, rgb))
    for (ca, _xa, ra), (cb, _xb, rb) in combinations(rgb_rows, 2):
        d = dist(ra, rb)
        min_distance[theme] = min(min_distance[theme], d)
        if d < min_dist:
            errors.append(f'{theme}: {ca}/{cb} distance {d:.1f} < {min_dist}')
if errors:
    for e in errors:
        print('palette: FAIL:', e, file=sys.stderr)
    raise SystemExit(1)
print('palette: PASS JSON parity + WCAG contrast/distinctness '
      f'dark_min_contrast={min_contrast["dark"]:.2f} '
      f'light_min_contrast={min_contrast["light"]:.2f} '
      f'dark_min_dist={min_distance["dark"]:.1f} '
      f'light_min_dist={min_distance["light"]:.1f} '
      f'min_contrast={threshold} min_dist={min_dist}')
PY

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
