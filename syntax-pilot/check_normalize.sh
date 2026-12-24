#!/usr/bin/env bash
# M7-T20 capture normalization/precedence/predicate checks.
set -euo pipefail
cd "$(dirname "$0")"

make -s build/syntax-pilot
BIN=./build/syntax-pilot
TMP=build/normalize-check
rm -rf "$TMP"
mkdir -p "$TMP"

python3 - <<'PY'
import random
from pathlib import Path

tmp = Path('build/normalize-check')
(tmp / 'crlf.go').write_bytes(b'package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n')
(tmp / 'empty.go').write_bytes(b'')
(tmp / 'newlines.go').write_bytes(b'\n\n')
(tmp / 'invalid_utf8.go').write_bytes(
    b'package main\n\n// \xff\xfe\x80 invalid \xc3\x28\nvar s = "ok \xff"\nfunc f() {}\n'
)
rng = random.Random(20261220)
(tmp / 'random.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
unit = 'func f(a int) int { return a + 1 }\n'
(tmp / 'timeout.go').write_text('package main\n' + unit * 40000, encoding='utf-8')
PY

# Raw / basic dense spans and quality stats
timeout 10s $BIN --lang go --spans fixtures/small.go > "$TMP/small_go.spans"
timeout 10s $BIN --lang go --quality --stats --quiet fixtures/small.go 2> "$TMP/small_go.stats"
timeout 10s $BIN --lang json --spans fixtures/small.json > "$TMP/small_json.spans"
timeout 10s $BIN --lang json --quality --stats --quiet fixtures/small.json 2> "$TMP/small_json.stats"
timeout 10s $BIN --lang c --spans fixtures/c_small.c > "$TMP/small_c.spans"
timeout 10s $BIN --lang c --quality --stats --quiet fixtures/c_small.c 2> "$TMP/small_c.stats"
timeout 10s $BIN --lang go --spans fixtures/multiline.go > "$TMP/multiline.spans"
timeout 10s $BIN --lang go --spans fixtures/multiline.go > "$TMP/multiline2.spans"
cmp "$TMP/multiline.spans" "$TMP/multiline2.spans"
sha256sum "$TMP/multiline.spans" "$TMP/multiline2.spans" | awk '{print $1}' | uniq -c | grep -q '^ *2 '

# M7-T25 fixed capture-quality reproductions + deterministic SHA repeats
for spec in "go m7t25_go.go m7t25_go" "c m7t25_c.c m7t25_c"; do
  set -- $spec
  timeout 10s $BIN --lang "$1" --spans "fixtures/$2" > "$TMP/$3.spans"
  timeout 10s $BIN --lang "$1" --spans "fixtures/$2" > "$TMP/$3_2.spans"
  cmp "$TMP/$3.spans" "$TMP/$3_2.spans"
  sha256sum "$TMP/$3.spans" "$TMP/$3_2.spans" | awk '{print $1}' | uniq -c | grep -q '^ *2 '
  timeout 10s $BIN --lang "$1" --quality --stats --quiet "fixtures/$2" 2> "$TMP/$3.stats"
done
for spec in "go broken_unterminated_string.go broken_str" "go broken_unterminated_comment.go broken_comment" "go broken_missing_brace.go broken_brace"; do
  set -- $spec
  timeout 10s $BIN --lang "$1" --spans "fixtures/$2" > "$TMP/$3.spans"
  timeout 10s $BIN --lang "$1" --spans "fixtures/$2" > "$TMP/$3_2.spans"
  cmp "$TMP/$3.spans" "$TMP/$3_2.spans"
  sha256sum "$TMP/$3.spans" "$TMP/$3_2.spans" | awk '{print $1}' | uniq -c | grep -q '^ *2 '
  timeout 10s $BIN --lang "$1" --quality --stats --quiet "fixtures/$2" 2> "$TMP/$3.stats"
done
timeout 10s $BIN --lang go --quality --stats --quiet fixtures/multiline.go 2> "$TMP/multiline.stats"
timeout 10s $BIN --lang go --spans ../logic-go/core.go > "$TMP/core.spans"
timeout 10s $BIN --lang go --quality --stats --quiet ../logic-go/core.go 2> "$TMP/core.stats"
timeout 10s $BIN --lang go --spans "$TMP/crlf.go" > "$TMP/crlf.spans"
timeout 10s $BIN --lang go --quality --stats --quiet "$TMP/crlf.go" 2> "$TMP/crlf.stats"
timeout 10s $BIN --lang go --spans "$TMP/empty.go" > "$TMP/empty.spans"
timeout 10s $BIN --lang go --quality --stats --quiet "$TMP/empty.go" 2> "$TMP/empty.stats"
timeout 10s $BIN --lang go --spans "$TMP/newlines.go" > "$TMP/newlines.spans"
timeout 10s $BIN --lang go --quality --stats --quiet "$TMP/newlines.go" 2> "$TMP/newlines.stats"
timeout 10s $BIN --lang go --spans "$TMP/invalid_utf8.go" > "$TMP/invalid_utf8.spans"
timeout 10s $BIN --lang go --quality --stats --quiet "$TMP/invalid_utf8.go" 2> "$TMP/invalid_utf8.stats"
timeout 10s $BIN --lang go --spans "$TMP/random.bin" > "$TMP/random.spans"
timeout 10s $BIN --lang go --quality --stats --quiet "$TMP/random.bin" 2> "$TMP/random.stats"
timeout 10s $BIN --lang go --spans "$TMP/random.bin" > "$TMP/random2.spans"
cmp "$TMP/random.spans" "$TMP/random2.spans"

# Caps / degrade
timeout 10s $BIN --lang go --spans --max-captures 3 ../logic-go/core.go > "$TMP/cap_captures.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --max-captures 3 ../logic-go/core.go 2> "$TMP/cap_captures.stats"
timeout 10s $BIN --lang go --spans --max-spans 4 ../logic-go/core.go > "$TMP/cap_spans.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --max-spans 4 ../logic-go/core.go 2> "$TMP/cap_spans.stats"
timeout 10s $BIN --lang go --spans --max-spans-per-line 2 fixtures/small.go > "$TMP/cap_line.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --max-spans-per-line 2 fixtures/small.go 2> "$TMP/cap_line.stats"
timeout 10s $BIN --lang go --spans --max-captures 0 fixtures/small.go > "$TMP/cap_zero.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --max-captures 0 fixtures/small.go 2> "$TMP/cap_zero.stats"

# Byte range window
timeout 10s $BIN --lang go --spans --range 20:80 fixtures/small.go > "$TMP/range_small.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --range 20:80 fixtures/small.go 2> "$TMP/range_small.stats"
python3 - <<'PY'
from pathlib import Path
data = Path('fixtures/multiline.go').read_bytes()
i = data.index('é'.encode())
Path('build/normalize-check/utf8_index.txt').write_text(str(i))
PY
UTF8_I=$(cat "$TMP/utf8_index.txt")
timeout 10s $BIN --lang go --spans --range "$((UTF8_I)):$((UTF8_I + 2))" fixtures/multiline.go > "$TMP/range_utf8.spans"
timeout 10s $BIN --lang go --quality --stats --quiet --range "$((UTF8_I)):$((UTF8_I + 2))" fixtures/multiline.go 2> "$TMP/range_utf8.stats"
timeout 10s $BIN --lang go --quality --stats --quiet --range "$((UTF8_I + 1)):$((UTF8_I + 2))" fixtures/multiline.go 2> "$TMP/range_utf8_cut.stats"

# Predicates
timeout 10s $BIN --lang go --query fixtures/query_eq.scm --spans fixtures/small.go > "$TMP/pred_eq.spans"
timeout 10s $BIN --lang go --query fixtures/query_eq.scm --quality --stats --quiet fixtures/small.go 2> "$TMP/pred_eq.stats"
timeout 10s $BIN --lang go --query fixtures/query_predicates.scm --spans fixtures/small.go > "$TMP/pred_all.spans"
timeout 10s $BIN --lang go --query fixtures/query_predicates.scm --quality --stats --quiet fixtures/small.go 2> "$TMP/pred_all.stats"
timeout 10s $BIN --lang go --query fixtures/query_not_any_of.scm --spans fixtures/small.go > "$TMP/pred_notany.spans"
timeout 10s $BIN --lang go --query fixtures/query_not_any_of.scm --quality --stats --quiet fixtures/small.go 2> "$TMP/pred_notany.stats"

# Timeout fallback on large input
timeout 10s $BIN --lang go --spans --stats --timeout-ms 0.5 --quiet "$TMP/timeout.go" 2> "$TMP/timeout.stats"
timeout 10s $BIN --lang plain --spans fixtures/small.go > "$TMP/plain.spans"
timeout 10s $BIN --lang plain --quality --stats --quiet fixtures/small.go 2> "$TMP/plain.stats"

python3 - <<'PY'
import json
from pathlib import Path

tmp = Path('build/normalize-check')
CLASSES = ['plain', 'comment', 'keyword', 'string', 'number', 'type', 'function',
           'variable', 'constant', 'regexp', 'preprocessor', 'meta', 'operator', 'error']


def stats(name):
    lines = [l for l in (tmp / (name + '.stats')).read_text().splitlines() if l.startswith('{')]
    assert lines, f'no stats line in {name}'
    return json.loads(lines[-1])


def parse_spans(name):
    out = []
    text = (tmp / (name + '.spans')).read_text()
    for ln in text.splitlines():
        parts = ln.split('\t')
        assert len(parts) == 4, f'bad span line: {ln!r}'
        line, s, e, cls = int(parts[0]), int(parts[1]), int(parts[2]), parts[3]
        assert cls in CLASSES, cls
        out.append((line, s, e, cls))
    return out


def boundary_ok(data, pos):
    return pos == 0 or pos == len(data) or (data[pos] & 0xC0) != 0x80


def check_dense(src, spans, st=None, window=None, allow_truncated=False, check_merged=True):
    data = Path(src).read_bytes()
    line_intervals = {}
    ls = 0
    line = 1
    while ls < len(data):
        nl = data.find(b'\n', ls)
        le = len(data) if nl < 0 else nl
        line_intervals[line] = (ls, le)
        if nl < 0:
            break
        ls = nl + 1
        line += 1
    ws, we = window if window else (0, len(data))
    expected = {}
    for ln, (ls, le) in line_intervals.items():
        f, t = max(ls, ws), min(le, we)
        if f < t:
            expected[ln] = (f, t)
    per = {}
    for line, s, e, cls in spans:
        assert 0 <= s < e <= len(data), (src, line, s, e)
        assert b'\n' not in data[s:e], (src, line, s, e)
        assert s >= ws and e <= we, (src, line, s, e, ws, we)
        per.setdefault(line, []).append((s, e, cls))
    for line, sl in per.items():
        assert line in expected, (src, line, 'span on unexpected line')
        f, t = expected[line]
        assert sl[0][0] == f, (src, line, sl[0][0], f)
        prev_e = sl[0][1]
        prev_cls = sl[0][2]
        for s, e, cls in sl[1:]:
            assert s == prev_e, (src, line, 'not dense', prev_e, s)
            if check_merged:
                assert cls != prev_cls, (src, line, 'adjacent same class', cls, s)
            prev_e = e
            prev_cls = cls
        if not allow_truncated:
            assert sl[-1][1] == t, (src, line, sl[-1][1], t)
    if not allow_truncated:
        assert set(per.keys()) == set(expected.keys()), (src, sorted(set(expected) - set(per)), sorted(set(per) - set(expected)))
    if st is not None and st.get('normalized'):
        assert st['spans'] == len(spans), (src, st['spans'], len(spans))
        counts = {c: 0 for c in CLASSES}
        bytes_by = {c: 0 for c in CLASSES}
        non_plain = 0
        lines_seen = []
        for line, s, e, cls in spans:
            counts[cls] += 1
            bytes_by[cls] += e - s
            if cls != 'plain':
                non_plain += 1
            if not lines_seen or lines_seen[-1] != line:
                lines_seen.append(line)
        assert st['span_class_counts'] == counts, (src, st['span_class_counts'], counts)
        assert st['span_class_bytes'] == bytes_by, (src, st['span_class_bytes'], bytes_by)
        assert st['token_spans'] == non_plain, (src, st['token_spans'], non_plain)
        assert st['lines_with_spans'] == len(lines_seen)
        assert st['covered_bytes'] == sum(e - s for _, s, e, _ in spans)
        assert st['line_bytes'] == sum(t - f for f, t in expected.values()), (src, st['line_bytes'], expected)
        if not st['spans_truncated']:
            assert abs(st['span_coverage_pct'] - 100.0) < 1e-6, (src, st['span_coverage_pct'])
            assert st['covered_bytes'] == st['line_bytes']
        assert st['line_bytes'] <= len(data)


# small Go sanity
g = stats('small_go')
assert g['root_has_error'] is False and g['unknown_capture_names'] == 0
assert g['query_error'] is None and g['degraded'] is False
for cls in ('comment', 'keyword', 'string', 'number', 'type', 'function', 'variable', 'operator'):
    assert g['span_class_counts'][cls] > 0, cls
check_dense('fixtures/small.go', parse_spans('small_go'), g)

j = stats('small_json')
assert j['root_has_error'] is False and j['unknown_capture_names'] == 0
check_dense('fixtures/small.json', parse_spans('small_json'), j)
assert j['span_class_counts']['constant'] > 0 and j['span_class_counts']['number'] > 0

c = stats('small_c')
assert c['root_has_error'] is False and c['unknown_capture_names'] == 0
assert c['captures_filtered'] > 0 and c['class_counts']['constant'] == 0
check_dense('fixtures/c_small.c', parse_spans('small_c'), c)

# multiline + UTF-8
ml = stats('multiline')
assert ml['root_has_error'] is False
ml_spans = parse_spans('multiline')
check_dense('fixtures/multiline.go', ml_spans, ml)
ml_data = Path('fixtures/multiline.go').read_bytes()
for _, s, e, _ in ml_spans:
    assert boundary_ok(ml_data, s) and boundary_ok(ml_data, e), ('utf8 boundary', s, e)
by_line = {}
for line, s, e, cls in ml_spans:
    by_line.setdefault(line, []).append((s, e, cls))
for line in (6, 7):
    assert [cls for _, _, cls in by_line[line]] == ['string'], (line, by_line[line])
for line in (9, 10):
    assert [cls for _, _, cls in by_line[line]] == ['comment'], (line, by_line[line])
assert any(b'\xe2\x9c\x93' in ml_data[s:e] for _, s, e, _ in ml_spans)
assert any(b'\xcf\x80' in ml_data[s:e] for _, s, e, _ in ml_spans)

core = stats('core')
assert core['root_has_error'] is False and core['degraded'] is False
assert core['captures_filtered'] > 0, 'Go builtin predicate filtering must stay active'
check_dense('../logic-go/core.go', parse_spans('core'), core)
crlf = stats('crlf')
check_dense(str(tmp / 'crlf.go'), parse_spans('crlf'), crlf)
empty = stats('empty')
assert empty['lines'] == 0 and empty['spans'] == 0 and empty['span_coverage_pct'] == 100.0
check_dense(str(tmp / 'empty.go'), parse_spans('empty'), empty)
nl = stats('newlines')
assert nl['lines'] == 2 and nl['spans'] == 0 and nl['span_coverage_pct'] == 100.0
check_dense(str(tmp / 'newlines.go'), parse_spans('newlines'), nl)

inv = stats('invalid_utf8')
inv_spans = parse_spans('invalid_utf8')
check_dense(str(tmp / 'invalid_utf8.go'), inv_spans, inv)
inv_data = (tmp / 'invalid_utf8.go').read_bytes()
assert any(b'\xff' in inv_data[s:e] for _, s, e, _ in inv_spans)

rnd = stats('random')
assert rnd['root_has_error'] is True and rnd['degraded'] in (False, True)
check_dense(str(tmp / 'random.bin'), parse_spans('random'), rnd)

# Caps / degrade
cc = stats('cap_captures')
assert cc['captures'] <= 3 and cc['captures_capped'] is True
assert cc['degraded'] is True and cc['degrade_reason'] == 'capture_cap'
assert all(c == 'plain' for _, _, _, c in parse_spans('cap_captures'))
check_dense('../logic-go/core.go', parse_spans('cap_captures'), cc)
cs = stats('cap_spans')
assert cs['spans'] <= 4 and cs['spans_truncated'] is True
assert cs['degraded'] is True and cs['degrade_reason'] == 'span_cap'
check_dense('../logic-go/core.go', parse_spans('cap_spans'), cs, allow_truncated=True)
cl = stats('cap_line')
assert cl['lines_degraded'] > 0 and cl['degrade_reason'] == 'line_span_cap'
cl_spans = parse_spans('cap_line')
check_dense('fixtures/small.go', cl_spans, cl)
line_counts = {}
for line, _, _, _ in cl_spans:
    line_counts[line] = line_counts.get(line, 0) + 1
assert max(line_counts.values()) <= 2, line_counts
cz = stats('cap_zero')
assert cz['captures'] == 0 and cz['captures_capped'] is True
check_dense('fixtures/small.go', parse_spans('cap_zero'), cz)

# Range windows
rs = stats('range_small')
assert rs['query_range'] == [20, 80]
check_dense('fixtures/small.go', parse_spans('range_small'), rs, window=(20, 80))
ru = stats('range_utf8')
assert ru['query_range'] == [int((tmp / 'utf8_index.txt').read_text()), int((tmp / 'utf8_index.txt').read_text()) + 2]
check_dense('fixtures/multiline.go', parse_spans('range_utf8'), ru, window=tuple(ru['query_range']))
ru_data = Path('fixtures/multiline.go').read_bytes()
for line, s, e, _ in parse_spans('range_utf8'):
    assert boundary_ok(ru_data, s) and boundary_ok(ru_data, e)
rcut = stats('range_utf8_cut')
assert rcut['query_range'][0] == rcut['query_range'][1]
for b in rcut['query_range']:
    assert boundary_ok(ru_data, b), (b, ru_data[b:b+2].hex())

# Predicates
eq = stats('pred_eq')
assert eq['predicates_total'] == 1 and eq['predicates_unsupported'] == 0
assert eq['captures'] == 1 and eq['captures_filtered'] > 0
eq_spans = parse_spans('pred_eq')
assert any(cls == 'constant' and Path('fixtures/small.go').read_bytes()[s:e] == b'greet'
           for _, s, e, cls in eq_spans)

pa = stats('pred_all')
assert pa['predicates_total'] == 6 and pa['predicates_unsupported'] == 1
assert pa['captures_filtered'] > 0 and pa['captures'] > 0
pa_spans = parse_spans('pred_all')
pa_data = Path('fixtures/small.go').read_bytes()
def class_of_text(spans, text):
    for _, s, e, cls in spans:
        if pa_data[s:e] == text:
            return cls
    return None
assert class_of_text(pa_spans, b'greet') == 'constant'
assert class_of_text(pa_spans, b'x') == 'meta'
assert class_of_text(pa_spans, b'fmt') == 'type'
assert any(cls == 'comment' for _, _, _, cls in pa_spans)

pn = stats('pred_notany')
assert pn['predicates_total'] == 1 and pn['predicates_unsupported'] == 0
pn_spans = parse_spans('pred_notany')
assert pn['captures'] > 0
greet_pos = pa_data.index(b'greet')
assert any(s <= greet_pos < e and cls == 'plain' for _, s, e, cls in pn_spans)
assert any(cls == 'variable' for _, _, _, cls in pn_spans)

# Timeout / plain fallback
to = stats('timeout')
assert to['timed_out'] is True and to['degraded'] is True
assert to['degrade_reason'] in ('parse_timeout', 'query_timeout'), to['degrade_reason']
assert to['spans'] > 0
assert to['span_class_counts']['plain'] == to['spans']
if not to['spans_truncated']:
    assert to['covered_bytes'] == to['line_bytes']
    assert abs(to['span_coverage_pct'] - 100.0) < 1e-6
pl = stats('plain')
assert pl['degraded'] is True and pl['degrade_reason'] == 'unsupported_language'
check_dense('fixtures/small.go', parse_spans('plain'), pl)

# M7-T25 fixed capture-quality checks
def class_at(spans, text, data, occurrence=0):
    pos = data.find(text)
    assert pos >= 0, text
    for _ in range(occurrence):
        pos = data.find(text, pos + 1)
        assert pos >= 0, text
    end = pos + len(text)
    for _, s, e, cls in spans:
        if s <= pos and e >= end:
            return cls
    raise AssertionError(f'no containing span for {text!r} at {pos}..{end}')

mq = stats('m7t25_go')
mq_spans = parse_spans('m7t25_go')
mq_data = Path('fixtures/m7t25_go.go').read_bytes()
assert mq['root_has_error'] is False and mq['unknown_capture_names'] == 0
check_dense('fixtures/m7t25_go.go', mq_spans, mq)
assert class_at(mq_spans, b'main', mq_data) == 'type'
for name in (b'Alpha', b'Beta', b'Single', b'Second', b'Max'):
    assert class_at(mq_spans, name, mq_data) == 'constant', name
for rune in (b"'a'", '\'✓\''.encode()):
    assert class_at(mq_spans, rune, mq_data) == 'constant', rune
assert mq['span_class_counts']['string'] == 0
assert mq['span_class_counts']['constant'] >= 8

mc = stats('m7t25_c')
mc_spans = parse_spans('m7t25_c')
mc_data = Path('fixtures/m7t25_c.c').read_bytes()
assert mc['root_has_error'] is False and mc['unknown_capture_names'] == 0
assert mc['captures_filtered'] > 0, 'C @constant predicate filtering must stay active'
check_dense('fixtures/m7t25_c.c', mc_spans, mc)
for tok in (b'#include', b'<stdio.h>', b'#define', b'STR', b'LIMIT', b'ADD'):
    assert class_at(mc_spans, tok, mc_data) == 'preprocessor', tok
for ch in (b"'x'", b"'ab'", b"'\\n'"):
    assert class_at(mc_spans, ch, mc_data) == 'constant', ch
assert mc['span_class_counts']['preprocessor'] > 0
assert mc['span_class_counts']['constant'] > 0

bs = stats('broken_str')
bs_spans = parse_spans('broken_str')
bs_data = Path('fixtures/broken_unterminated_string.go').read_bytes()
assert bs['root_has_error'] is True
check_dense('fixtures/broken_unterminated_string.go', bs_spans, bs)
bad_str = b'"this string never closes'
bs_start = bs_data.index(bad_str)
bs_end = bs_start + len(bad_str)
assert any(cls == 'error' and s <= bs_start and e >= bs_end
           for _, s, e, cls in bs_spans)
assert not any(cls == 'variable' and s >= bs_start and e <= bs_end
               for _, s, e, cls in bs_spans)

bc = stats('broken_comment')
bc_spans = parse_spans('broken_comment')
bc_data = Path('fixtures/broken_unterminated_comment.go').read_bytes()
assert bc['root_has_error'] is True
check_dense('fixtures/broken_unterminated_comment.go', bc_spans, bc)
bad_comment = b'/* this block comment never closes'
bc_start = bc_data.index(bad_comment)
bc_end = bc_start + len(bad_comment)
assert any(cls == 'error' and s <= bc_start and e >= bc_end
           for _, s, e, cls in bc_spans)
assert not any(cls in ('variable', 'plain') and s < bc_end and e > bc_start
               for _, s, e, cls in bc_spans)

bm = stats('broken_brace')
bm_spans = parse_spans('broken_brace')
assert bm['root_has_error'] is True
check_dense('fixtures/broken_missing_brace.go', bm_spans, bm)
assert bm['span_class_counts']['error'] > 0
for bad in (b'{\n\tif', b'{\n\t\tprintln'):
    pos = Path('fixtures/broken_missing_brace.go').read_bytes().index(bad)
    assert any(cls == 'error' and s <= pos < e for _, s, e, cls in bm_spans), bad

print('normalization checks: PASS')
PY
