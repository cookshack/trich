#!/usr/bin/env python3
"""M7-T20 normalization/quality benchmark on real and generated sources.

Runs the standalone harness in --quality/--spans mode, checks dense-span
invariants and repeated-run determinism, and writes results/quality.json and
results/quality.txt.
"""
import hashlib
import json
import os
import random
import statistics
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent
BIN = ROOT / 'build' / 'syntax-pilot'
FIX = ROOT / 'build' / 'quality'
RESULTS = ROOT / 'results'
REAL = ROOT.parent / 'logic-go'
FIXTURES = ROOT / 'fixtures'
CLASSES = ['plain', 'comment', 'keyword', 'string', 'number', 'type', 'function',
           'variable', 'constant', 'regexp', 'preprocessor', 'meta', 'operator', 'error']
NUM_FIELDS = ['read_ms', 'parse_ms', 'query_new_ms', 'query_ms', 'normalize_ms',
              'teardown_ms', 'total_ms', 'rss_kb', 'peak_rss_kb',
              'spans_per_sec', 'tokens_per_sec']
STATIC_FIELDS = [
    'lang', 'bytes', 'lines', 'captures', 'matches', 'captures_seen',
    'captures_filtered', 'matches_filtered', 'predicates_evaluated',
    'predicates_total', 'predicates_unsupported', 'zero_length_captures',
    'captures_capped', 'root_has_error', 'timed_out', 'parse_ok',
    'unknown_capture_names', 'class_counts', 'max_captures', 'max_spans',
    'max_spans_per_line', 'overlapping_captures', 'nested_captures',
    'equal_span_captures', 'overlap_bytes', 'overlap_segments', 'spans',
    'token_spans', 'lines_with_spans', 'covered_bytes', 'line_bytes',
    'non_plain_bytes', 'plain_bytes', 'span_coverage_pct', 'token_coverage_pct',
    'lines_degraded', 'spans_truncated', 'degraded', 'degrade_reason',
    'span_class_counts', 'span_class_bytes', 'query_range', 'query_error',
]


def go_unit(i: int) -> str:
    return (
        f'// block {i}\n'
        f'func f{i}(a int, b string) int {{\n'
        f'\tx{i} := a + {i}\n'
        f'\tif x{i} > 0 {{\n'
        f'\t\tprintln(b, x{i}, "text {i}")\n'
        f'\t}}\n'
        f'\treturn x{i}\n'
        f'}}\n'
        f'\n'
    )


def gen_go_target(path: Path, target_bytes: int) -> None:
    parts = ['package main\n\n']
    size = len(parts[0])
    i = 0
    while size < target_bytes:
        unit = go_unit(i)
        parts.append(unit)
        size += len(unit.encode())
        i += 1
    path.write_text(''.join(parts), encoding='utf-8')


def make_fixtures() -> None:
    FIX.mkdir(parents=True, exist_ok=True)
    gen_go_target(FIX / '100kb.go', 100 * 1024)
    gen_go_target(FIX / '1mb.go', 1024 * 1024)
    rng = random.Random(20261220)
    (FIX / 'random_4kb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
    (FIX / 'random_100kb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(100 * 1024)))
    (FIX / 'random_1mb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(1024 * 1024)))
    core = (REAL / 'core.go').read_bytes()
    (FIX / 'broken_core_truncated.go').write_bytes(core[: int(len(core) * 0.6)])


def run_stats(case_path: Path, argv) -> dict:
    p = subprocess.run([str(BIN), '--quality', '--stats', '--quiet', *argv, str(case_path)],
                       capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(f'harness failed ({p.returncode}): {argv} {case_path}\n{p.stderr}')
    lines = [ln for ln in p.stderr.splitlines() if ln.startswith('{')]
    if not lines:
        raise SystemExit(f'no stats line: {argv} {case_path}\n{p.stderr}')
    return json.loads(lines[-1])


def run_spans(case_path: Path, argv) -> str:
    p = subprocess.run([str(BIN), '--spans', *argv, str(case_path)],
                       capture_output=True)
    if p.returncode != 0:
        raise SystemExit(f'spans failed ({p.returncode}): {argv} {case_path}\n{p.stderr[:500]}')
    return p.stdout.decode('utf-8')


def parse_spans(text: str):
    out = []
    for ln in text.splitlines():
        parts = ln.split('\t')
        if len(parts) != 4:
            raise SystemExit(f'bad span line: {ln!r}')
        line, s, e, cls = int(parts[0]), int(parts[1]), int(parts[2]), parts[3]
        if cls not in CLASSES:
            raise SystemExit(f'bad class: {cls!r}')
        out.append((line, s, e, cls))
    return out


def check_dense(path: Path, spans, st: dict):
    data = path.read_bytes()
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
    if 'query_range' in st:
        ws, we = st['query_range']
    else:
        ws, we = 0, len(data)
    expected = {}
    for ln, (ls, le) in line_intervals.items():
        f, t = max(ls, ws), min(le, we)
        if f < t:
            expected[ln] = (f, t)
    per = {}
    for line, s, e, cls in spans:
        if not (0 <= s < e <= len(data)):
            raise SystemExit(f'{path}: bad span bounds {line} {s} {e}')
        if b'\n' in data[s:e]:
            raise SystemExit(f'{path}: span crosses newline {line} {s} {e}')
        if not (s >= ws and e <= we):
            raise SystemExit(f'{path}: span outside window {line} {s} {e} {ws} {we}')
        per.setdefault(line, []).append((s, e, cls))
    for line, sl in per.items():
        if line not in expected:
            raise SystemExit(f'{path}: span on unexpected line {line}')
        f, t = expected[line]
        if sl[0][0] != f:
            raise SystemExit(f'{path}: line {line} starts {sl[0][0]} != {f}')
        prev_e, prev_cls = sl[0][1], sl[0][2]
        for s, e, cls in sl[1:]:
            if s != prev_e:
                raise SystemExit(f'{path}: line {line} gap/overlap {prev_e}..{s}')
            if cls == prev_cls:
                raise SystemExit(f'{path}: line {line} unmerged same class {cls}')
            prev_e, prev_cls = e, cls
    if not st['spans_truncated']:
        if set(per.keys()) != set(expected.keys()):
            raise SystemExit(f'{path}: missing/extra lines {sorted(set(expected) - set(per))} '
                             f'{sorted(set(per) - set(expected))}')
        for line, sl in per.items():
            if sl[-1][1] != expected[line][1]:
                raise SystemExit(f'{path}: line {line} ends {sl[-1][1]} != {expected[line][1]}')
    if len(spans) != st['spans']:
        raise SystemExit(f'{path}: span count {len(spans)} != stats {st["spans"]}')
    counts = {c: 0 for c in CLASSES}
    bytes_by = {c: 0 for c in CLASSES}
    for _, s, e, cls in spans:
        counts[cls] += 1
        bytes_by[cls] += e - s
    if counts != st['span_class_counts'] or bytes_by != st['span_class_bytes']:
        raise SystemExit(f'{path}: span class histogram mismatch')
    return True


def median_stats(rows):
    out = {'median': {}, 'min': {}, 'max': {}}
    for f in NUM_FIELDS:
        vals = [r[f] for r in rows if f in r]
        if vals:
            out['median'][f] = round(statistics.median(vals), 4)
            out['min'][f] = round(min(vals), 4)
            out['max'][f] = round(max(vals), 4)
    return out



CLASS_EXPECTATIONS = {
    'm7t25_go': [
        (b'main', 'type'),
        (b'Alpha', 'constant'),
        (b'Beta', 'constant'),
        (b'Single', 'constant'),
        (b'Second', 'constant'),
        (b"'a'", 'constant'),
    ],
    'm7t25_c': [
        (b'#include', 'preprocessor'),
        (b'<stdio.h>', 'preprocessor'),
        (b'#define', 'preprocessor'),
        (b'STR', 'preprocessor'),
        (b'LIMIT', 'preprocessor'),
        (b'ADD', 'preprocessor'),
        (b"'x'", 'constant'),
        (b"'ab'", 'constant'),
        (b"'\\n'", 'constant'),
    ],
}


def main() -> int:
    if not BIN.exists():
        print('build/syntax-pilot missing; run make first', file=sys.stderr)
        return 2
    make_fixtures()
    RESULTS.mkdir(parents=True, exist_ok=True)
    cases = [
        ('core.go', REAL / 'core.go', [], 7),
        ('service.go', REAL / 'service.go', [], 7),
        ('views.go', REAL / 'views.go', [], 7),
        ('scenario.go', REAL / 'scenario.go', [], 7),
        ('small_go', FIXTURES / 'small.go', [], 7),
        ('small_json', FIXTURES / 'small.json', [], 7),
        ('small_c', FIXTURES / 'c_small.c', [], 7),
        ('m7t25_go', FIXTURES / 'm7t25_go.go', [], 5),
        ('m7t25_c', FIXTURES / 'm7t25_c.c', [], 5),
        ('go_100kb', FIX / '100kb.go', [], 5),
        ('go_1mb', FIX / '1mb.go', [], 3),
        ('broken_unterminated_string', FIXTURES / 'broken_unterminated_string.go', [], 3),
        ('broken_unterminated_comment', FIXTURES / 'broken_unterminated_comment.go', [], 3),
        ('broken_missing_brace', FIXTURES / 'broken_missing_brace.go', [], 3),
        ('broken_core_truncated', FIX / 'broken_core_truncated.go', [], 3),
        ('random_4kb', FIX / 'random_4kb.bin', ['--lang', 'go'], 5),
        ('random_100kb', FIX / 'random_100kb.bin', ['--lang', 'go'], 2),
        ('random_1mb_timeout_200ms', FIX / 'random_1mb.bin',
         ['--lang', 'go', '--timeout-ms', '200'], 2),
        ('core_window_4kb', REAL / 'core.go', ['--range', '0:4096'], 7),
        ('go_1mb_max_captures_100k', FIX / '1mb.go',
         ['--max-captures', '100000'], 3),
        ('small_plain_fallback', FIXTURES / 'small.go', ['--lang', 'plain'], 5),
    ]
    results = {
        'binary': str(BIN.relative_to(ROOT)),
        'binary_bytes': BIN.stat().st_size,
        'cases': {},
    }
    for name, path, extra, repeats in cases:
        print('case', name, flush=True)
        rows = [run_stats(path, extra) for _ in range(repeats)]
        base = rows[-1]
        for f in STATIC_FIELDS:
            if f in base:
                vals = [r.get(f) for r in rows]
                if any(v != vals[0] for v in vals[1:]):
                    raise SystemExit(f'{name}: nondeterministic stats field {f}: {vals}')
        spans1 = run_spans(path, extra)
        spans2 = run_spans(path, extra)
        if spans1 != spans2:
            raise SystemExit(f'{name}: span output not deterministic')
        sha = hashlib.sha256(spans1.encode('utf-8')).hexdigest()
        spans = parse_spans(spans1)
        check_dense(path, spans, base)
        data_bytes = path.read_bytes()
        if name in CLASS_EXPECTATIONS:
            for token, want in CLASS_EXPECTATIONS[name]:
                pos = data_bytes.find(token)
                if pos < 0:
                    raise SystemExit(f'{name}: token {token!r} not found')
                end = pos + len(token)
                got = next((cls for _, s, e, cls in spans
                            if s <= pos and e >= end), None)
                if got != want:
                    raise SystemExit(f'{name}: {token!r} class {got!r} != {want!r}')
        entry = {
            'source': Path(os.path.relpath(path, ROOT)).as_posix(),
            'args': extra,
            'repeats': repeats,
            'deterministic': True,
            'span_sha256': sha,
            'dense_ok': True,
        }
        entry.update(median_stats(rows))
        for f in STATIC_FIELDS:
            if f in base:
                entry[f] = base[f]
        results['cases'][name] = entry
    (RESULTS / 'quality.json').write_text(json.dumps(results, indent=2) + '\n')

    lines = [
        f'binary: {results["binary"]} ({results["binary_bytes"]} bytes)',
        'All spans deterministic across repeated --spans runs and dense per-line '
        '(coverage 100%, no newline-crossing spans).',
        '',
        f'{"case":29} {"bytes":>9} {"lines":>7} {"caps":>7} {"filt":>5} {"ovlcap":>6} '
        f'{"nest":>5} {"eqspan":>6} {"spans":>7} {"toksp":>6} {"cov%":>6} {"tok%":>6} '
        f'{"tok/s":>9} {"parse":>8} {"query":>8} {"norm":>7} {"total":>8} {"peakKiB":>8} '
        f'{"det":>3} {"degraded":>8}',
    ]
    for name, r in results['cases'].items():
        m = r['median']
        deg = r['degrade_reason'] or '-'
        lines.append(
            f'{name:29} {r.get("bytes", 0):9d} {r.get("lines", 0):7d} '
            f'{r.get("captures", 0):7d} {r.get("captures_filtered", 0):5d} '
            f'{r.get("overlapping_captures", 0):6d} {r.get("nested_captures", 0):5d} '
            f'{r.get("equal_span_captures", 0):6d} {r.get("spans", 0):7d} '
            f'{r.get("token_spans", 0):6d} {r.get("span_coverage_pct", 0):6.2f} '
            f'{r.get("token_coverage_pct", 0):6.1f} {m.get("tokens_per_sec", 0):9.1f} '
            f'{m.get("parse_ms", 0):8.2f} {m.get("query_ms", 0):8.2f} '
            f'{m.get("normalize_ms", 0):7.2f} {m.get("total_ms", 0):8.2f} '
            f'{m.get("peak_rss_kb", 0):8.0f} Y {deg:>8}'
        )
    lines.append('')
    lines.append('Span class histograms (span counts; bytes in quality.json):')
    header = f'{"case":29} ' + ' '.join(f'{c[:5]:>6}' for c in CLASSES)
    lines.append(header)
    for name, r in results['cases'].items():
        hist = r.get('span_class_counts', {})
        row = f'{name:29} ' + ' '.join(f'{hist.get(c, 0):6d}' for c in CLASSES)
        lines.append(row)
    text = '\n'.join(lines) + '\n'
    (RESULTS / 'quality.txt').write_text(text)
    print(text)
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
