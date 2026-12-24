#!/usr/bin/env bash
# M7-T17 standalone pilot functional smoke/check script.
set -euo pipefail
cd "$(dirname "$0")"

make -s build/syntax-pilot
BIN=./build/syntax-pilot
TMP=build/run-check
mkdir -p "$TMP"

$BIN --lang go fixtures/small.go > "$TMP/small_go.out"
$BIN --lang go --stats --quiet fixtures/small.go 2> "$TMP/small_go.stats"
$BIN --lang json fixtures/small.json > "$TMP/small_json.out"
$BIN --lang json --stats --quiet fixtures/small.json 2> "$TMP/small_json.stats"
$BIN --lang c fixtures/c_small.c > "$TMP/small_c.out"
$BIN --lang c --stats --quiet fixtures/c_small.c 2> "$TMP/small_c.stats"

for f in broken_unterminated_string.go broken_unterminated_comment.go broken_missing_brace.go; do
  timeout 5s $BIN --lang go --stats --quiet "fixtures/$f" 2> "$TMP/$f.stats"
done
python3 - <<'PY'
from pathlib import Path
import random

# deterministic random bytes (NUL + invalid UTF-8 + arbitrary bytes)
rng = random.Random(20261220)
Path('build/run-check/random.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
# a large-enough Go input to exercise parse cancellation
unit = 'func f(a int) int { return a + 1 }\n'
Path('build/run-check/timeout.go').write_text('package main\n' + unit * 40000)
PY
timeout 5s $BIN --lang go --stats --quiet "$TMP/random.bin" 2> "$TMP/random.stats"
$BIN --lang go --stats --quiet --incremental fixtures/small.go 2> "$TMP/incremental.stats"
$BIN --lang go --stats --quiet --timeout-ms 0.5 "$TMP/timeout.go" 2> "$TMP/timeout.stats"

python3 - <<'PY'
import json
from pathlib import Path

tmp = Path('build/run-check')

def stats(name):
    lines = [l for l in (tmp / name).read_text().splitlines() if l.startswith('{')]
    assert lines, f'no stats line in {name}'
    return json.loads(lines[-1])

go = stats('small_go.stats')
assert go['lang'] == 'go' and go['captures'] > 0 and not go['root_has_error']
assert go['query_error'] is None and go['unknown_capture_names'] == 0
for cls in ('comment', 'keyword', 'string', 'number', 'type', 'function', 'variable'):
    assert go['class_counts'][cls] > 0, cls
go_out = (tmp / 'small_go.out').read_text().splitlines()
assert any('\tcomment\t' in l for l in go_out)
assert any('\tkeyword\t' in l for l in go_out)
assert any('\tfunction\t' in l for l in go_out)

js = stats('small_json.stats')
assert js['captures'] > 0 and not js['root_has_error'] and js['unknown_capture_names'] == 0
for cls in ('string', 'number', 'constant'):
    assert js['class_counts'][cls] > 0, cls

c = stats('small_c.stats')
assert c['captures'] > 0 and not c['root_has_error'] and c['unknown_capture_names'] == 0

for name in ('broken_unterminated_string.go.stats', 'broken_unterminated_comment.go.stats',
             'broken_missing_brace.go.stats', 'random.stats'):
    s = stats(name)
    assert s['parse_ok'] and not s['timed_out'], name
    assert s['captures'] >= 0, name
    print(f'{name}: parse_ms={s["parse_ms"]} query_ms={s["query_ms"]} '
          f'captures={s["captures"]} root_has_error={s["root_has_error"]} '
          f'rss_kb={s["peak_rss_kb"]}')
assert stats('broken_unterminated_string.go.stats')['root_has_error']
assert stats('broken_unterminated_comment.go.stats')['root_has_error']
assert stats('broken_missing_brace.go.stats')['root_has_error']
assert stats('random.stats')['root_has_error']

inc = stats('incremental.stats')
assert inc['changed_ranges'] > 0 and inc['incremental_ms'] >= 0
assert inc['edit_line'] > 0
print(f'incremental: parse_ms={inc["parse_ms"]} incremental_ms={inc["incremental_ms"]} '
      f'changed_ranges={inc["changed_ranges"]} changed_bytes={inc["changed_bytes"]}')

to = stats('timeout.stats')
assert to['timed_out'], 'timeout case did not cancel'
print(f'timeout: parse_ok={to["parse_ok"]} timed_out={to["timed_out"]} parse_ms={to["parse_ms"]}')
print('run.sh: PASS')
PY

if [ "${SKIP_NORMALIZE:-0}" != "1" ]; then
  ./check_normalize.sh
fi
