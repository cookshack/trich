#!/usr/bin/env bash
# M7-T27 host syntax bridge checks (run standalone or from syntax_check.sh).
#
# Verifies C unit tests (full-doc Go/JSON/C/JS/Python + SQL/HTML/XML/Make/CMake/
# JSX/broken/random/invalid UTF-8/CRLF/long-line, windowed global mapping,
# allowlist disable, caps/fallback, stale revision, cache, coalescing,
# timeout/cancel, destroy pending, concurrent bridges, RSS cycles),
# 1MB/10MB window bench, palette JSON/C parity + contrast/distinctness, and
# deterministic SHA-256 span repeats.
set -euo pipefail
cd "$(dirname "$0")"

OPT=${OPT:--O2}
make -s build/libtrich_syntax.a build/host_bridge_test

TMP=build/host-bridge-check
rm -rf "$TMP"
mkdir -p "$TMP"
LOG="$TMP/host_bridge_check.log"
: > "$LOG"

say() {
  printf '%s\n' "$*" | tee -a "$LOG"
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

say "host-bridge-check: archive/link"
for obj in tree-sitter.o go_parser.o json_parser.o c_parser.o \
  js_parser.o js_scanner.o py_parser.o py_scanner.o sql_parser.o sql_scanner.o \
  html_parser.o html_scanner.o xml_parser.o xml_scanner.o make_parser.o \
  cmake_parser.o cmake_scanner.o css_parser.o css_scanner.o trich_syntax.o \
  host_bridge.o; do
  ar t build/libtrich_syntax.a | grep -qx "$obj" || fail "archive missing $obj"
done
if ldd build/host_bridge_test 2>/dev/null | grep -qi 'tree-sitter'; then
  fail "host_bridge_test links a shared tree-sitter library"
fi
say "host-bridge-check: host_bridge_test links no shared tree-sitter"

say "host-bridge-check: unit tests"
./build/host_bridge_test | tee -a "$LOG"

say "host-bridge-check: 1MB/10MB window bench"
./build/host_bridge_test --bench | tee -a "$LOG"

say "host-bridge-check: palette JSON/C parity + contrast"
./build/host_bridge_test --palette > "$TMP/palette_c.txt"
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
            if ratio < threshold:
                errors.append(f'{theme}.{cls} contrast {ratio:.2f} < {threshold}')
        rgb_rows.append((cls, color, rgb))
    for (ca, _xa, ra), (cb, _xb, rb) in combinations(rgb_rows, 2):
        d = dist(ra, rb)
        if d < min_dist:
            errors.append(f'{theme}: {ca}/{cb} distance {d:.1f} < {min_dist}')
if errors:
    for e in errors:
        print('palette: FAIL:', e, file=sys.stderr)
    raise SystemExit(1)
print('palette: PASS JSON parity + WCAG contrast/distinctness (14 classes x dark/light)')
PY

say "host-bridge-check: deterministic SHA-256 repeats"
python3 - <<'PY'
import random
from pathlib import Path

tmp = Path('build/host-bridge-check')
(tmp / 'crlf.go').write_bytes(b'package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n')
(tmp / 'invalid_utf8.go').write_bytes(
    b'package main\n\n// \xff\xfe\x80 invalid \xc3\x28\nvar s = "ok \xff"\nfunc f() {}\n'
)
(tmp / 'longline.go').write_bytes(
    b'package main\nvar s = "' + b'a' * 20000 + b'"\n'
)
rng = random.Random(20261220)
(tmp / 'random.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
PY

check_sha() {
  local name=$1
  shift
  ./build/host_bridge_test --dump "$@" > "$TMP/sha1.out"
  ./build/host_bridge_test --dump "$@" > "$TMP/sha2.out"
  if ! cmp -s "$TMP/sha1.out" "$TMP/sha2.out"; then
    fail "sha repeat: $name"
  fi
  if [ "$(head -n 1 "$TMP/sha1.out" | cut -d' ' -f1)" != "status=ready" ]; then
    fail "dump not ready: $name: $(head -n 1 "$TMP/sha1.out")"
  fi
  local h
  h=$(sha256sum "$TMP/sha1.out" | awk '{print $1}')
  say "sha256: $h $name ($(($(wc -l < "$TMP/sha1.out") - 1)) spans)"
}

check_sha small_go fixtures/small.go go
check_sha small_json fixtures/small.json json
check_sha small_c fixtures/c_small.c c
check_sha small_js fixtures/small.js js
check_sha small_jsx fixtures/small.jsx js
check_sha small_py fixtures/small.py py
check_sha m7t25_go fixtures/m7t25_go.go go
check_sha m7t25_c fixtures/m7t25_c.c c
check_sha m7t25_js fixtures/m7t25_js.js js
check_sha m7t25_py fixtures/m7t25_py.py py
check_sha broken_js fixtures/broken_js.js js
check_sha broken_py fixtures/broken_py.py py
check_sha multiline fixtures/multiline.go go
check_sha broken_string fixtures/broken_unterminated_string.go go
check_sha broken_comment fixtures/broken_unterminated_comment.go go
check_sha broken_brace fixtures/broken_missing_brace.go go
check_sha crlf "$TMP/crlf.go" go
check_sha invalid_utf8 "$TMP/invalid_utf8.go" go
check_sha random_4kb "$TMP/random.bin" go
check_sha longline "$TMP/longline.go" go
check_sha small_sql fixtures/small.sql sql
check_sha small_html fixtures/small.html html
check_sha small_xml fixtures/small.xml xml
check_sha small_make fixtures/Makefile make
check_sha small_cmake fixtures/CMakeLists.txt cmake
check_sha small_css fixtures/small.css css
check_sha broken_sql fixtures/broken_sql.sql sql
check_sha broken_html fixtures/broken_html.html html
check_sha broken_xml fixtures/broken_xml.xml xml
check_sha broken_make fixtures/broken_make.mk make
check_sha broken_cmake fixtures/broken_cmake.cmake cmake
check_sha broken_css fixtures/broken_css.css css
check_sha window_go fixtures/small.go go 1 3 5
check_sha window_multiline fixtures/multiline.go go 2 4 10
check_sha window_js fixtures/small.js js 2 4 6
check_sha window_py fixtures/small.py py 2 5 10
check_sha window_sql fixtures/small.sql sql 1 4 5
check_sha window_css fixtures/small.css css 1 5 10

./build/host_bridge_test --dump fixtures/small.go go 1 3 5 > "$TMP/window.out"
grep -q 'window=5:8' "$TMP/window.out" || fail "window dump missing global range 5:8"
python3 - "$TMP/window.out" <<'PY'
import sys
from pathlib import Path
lines = Path(sys.argv[1]).read_text().splitlines()
assert lines and lines[0].startswith('status=ready'), lines[:1]
spans = [l.split() for l in lines[1:]]
assert spans, 'window produced no spans'
for s in spans:
    gline = int(s[0])
    assert 5 <= gline < 8, f'global line {gline} outside window 5:8'
print(f'window mapping: PASS {len(spans)} spans in global lines 5:7')
PY

say "host-bridge-check: PASS"
