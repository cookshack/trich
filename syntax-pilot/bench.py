#!/usr/bin/env python3
"""Deterministic M7-T17 syntax-pilot benchmark runner.

Generates fixtures under build/fixtures, runs the standalone harness with
--quiet --stats, and writes results/bench.json plus results/bench.txt.
"""
import json
import os
import random
import subprocess
import statistics
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent
BIN = ROOT / 'build' / 'syntax-pilot'
FIX = ROOT / 'build' / 'fixtures'
RESULTS = ROOT / 'results'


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


def gen_go_200k(path: Path) -> None:
    lines = ['package main\n', '\n']
    for i in range(199998):
        lines.append(f'var v{i:06d} = {i} // line {i:06d} padding padding padding padding\n')
    path.write_text(''.join(lines), encoding='utf-8')


def gen_json_target(path: Path, target_bytes: int) -> None:
    items = []
    size = 2
    i = 0
    while size < target_bytes:
        item = (
            f'{{"id": {i}, "name": "item {i}", "active": {"true" if i % 2 else "false"}, '
            f'"tags": ["a", "b"], "score": {i}.5, "nested": {{"ok": true, "v": null}}}}'
        )
        items.append(item)
        size += len(item.encode()) + 2
        i += 1
    path.write_text('[\n' + ',\n'.join(items) + '\n]\n', encoding='utf-8')


def make_fixtures() -> None:
    FIX.mkdir(parents=True, exist_ok=True)
    gen_go_target(FIX / '100kb.go', 100 * 1024)
    gen_go_target(FIX / '1mb.go', 1024 * 1024)
    gen_go_target(FIX / '10mb.go', 10 * 1024 * 1024)
    gen_go_200k(FIX / '200k.go')
    gen_json_target(FIX / '100kb.json', 100 * 1024)
    gen_json_target(FIX / '1mb.json', 1024 * 1024)
    rng = random.Random(20261220)
    (FIX / 'random_4kb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(4096)))
    (FIX / 'random_100kb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(100 * 1024)))
    (FIX / 'random_1mb.bin').write_bytes(bytes(rng.randrange(256) for _ in range(1024 * 1024)))


def run_case(argv, repeats):
    rows = []
    for _ in range(repeats):
        p = subprocess.run([str(BIN), *argv], capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f'harness failed ({p.returncode}): {argv}\n{p.stderr}')
        lines = [ln for ln in p.stderr.splitlines() if ln.startswith('{')]
        if not lines:
            raise SystemExit(f'no stats line: {argv}\n{p.stderr}')
        rows.append(json.loads(lines[-1]))
    fields = ['read_ms', 'parse_ms', 'query_new_ms', 'query_ms', 'teardown_ms', 'total_ms', 'incremental_ms', 'rss_kb', 'peak_rss_kb']
    out = {'runs': repeats, 'median': {}, 'min': {}, 'max': {}}
    for f in fields:
        vals = [r[f] for r in rows if f in r]
        if vals:
            out['median'][f] = round(statistics.median(vals), 4)
            out['min'][f] = round(min(vals), 4)
            out['max'][f] = round(max(vals), 4)
    last = rows[-1]
    for k in ['lang', 'bytes', 'lines', 'captures', 'matches', 'query_capture_types',
              'root_has_error', 'timed_out', 'parse_ok', 'unknown_capture_names',
              'changed_ranges', 'changed_bytes', 'edit_line', 'query_error']:
        if k in last:
            out[k] = last[k]
    if 'class_counts' in last:
        out['class_counts'] = last['class_counts']
    return out


def measure_startup(repeats=40):
    vals = []
    for _ in range(repeats):
        t0 = time.perf_counter()
        p = subprocess.run([str(BIN), '--version'], capture_output=True, text=True)
        vals.append((time.perf_counter() - t0) * 1000.0)
        if p.returncode != 0:
            raise SystemExit('startup run failed')
    return {
        'runs': repeats,
        'median_ms': round(statistics.median(vals), 4),
        'min_ms': round(min(vals), 4),
        'max_ms': round(max(vals), 4),
    }


def main() -> int:
    if not BIN.exists():
        print('build/syntax-pilot missing; run make first', file=sys.stderr)
        return 2
    make_fixtures()
    RESULTS.mkdir(parents=True, exist_ok=True)
    cases = [
        ('small_go', ['--lang', 'go', '--quiet', '--stats', str(ROOT / 'fixtures' / 'small.go')], 25),
        ('small_json', ['--lang', 'json', '--quiet', '--stats', str(ROOT / 'fixtures' / 'small.json')], 25),
        ('small_c', ['--lang', 'c', '--quiet', '--stats', str(ROOT / 'fixtures' / 'c_small.c')], 25),
        ('broken_unterminated_string', ['--lang', 'go', '--quiet', '--stats', str(ROOT / 'fixtures' / 'broken_unterminated_string.go')], 25),
        ('broken_unterminated_comment', ['--lang', 'go', '--quiet', '--stats', str(ROOT / 'fixtures' / 'broken_unterminated_comment.go')], 25),
        ('broken_missing_brace', ['--lang', 'go', '--quiet', '--stats', str(ROOT / 'fixtures' / 'broken_missing_brace.go')], 25),
        ('broken_random_4kb_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / 'random_4kb.bin')], 25),
        ('broken_random_100kb_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / 'random_100kb.bin')], 10),
        ('100kb_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / '100kb.go')], 10),
        ('1mb_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / '1mb.go')], 5),
        ('10mb_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / '10mb.go')], 3),
        ('200k_line_go', ['--lang', 'go', '--quiet', '--stats', str(FIX / '200k.go')], 3),
        ('100kb_json', ['--lang', 'json', '--quiet', '--stats', str(FIX / '100kb.json')], 10),
        ('1mb_json', ['--lang', 'json', '--quiet', '--stats', str(FIX / '1mb.json')], 5),
        ('small_go_incremental', ['--lang', 'go', '--quiet', '--stats', '--incremental', str(ROOT / 'fixtures' / 'small.go')], 25),
        ('100kb_go_incremental', ['--lang', 'go', '--quiet', '--stats', '--incremental', str(FIX / '100kb.go')], 10),
        ('1mb_go_incremental', ['--lang', 'go', '--quiet', '--stats', '--incremental', str(FIX / '1mb.go')], 5),
        ('10mb_go_incremental', ['--lang', 'go', '--quiet', '--stats', '--incremental', str(FIX / '10mb.go')], 3),
        ('10mb_go_timeout_1ms', ['--lang', 'go', '--quiet', '--stats', '--timeout-ms', '1', str(FIX / '10mb.go')], 3),
        ('broken_random_1mb_go_timeout', ['--lang', 'go', '--quiet', '--stats', '--timeout-ms', '200', str(FIX / 'random_1mb.bin')], 3),
        ('10mb_go_parse_only', ['--lang', 'go', '--quiet', '--stats', '--no-query', str(FIX / '10mb.go')], 3),
        ('10mb_go_window_4kb_query', ['--lang', 'go', '--quiet', '--stats', '--range', '0:4096', str(FIX / '10mb.go')], 3),
    ]
    results = {
        'binary': str(BIN.relative_to(ROOT)),
        'binary_bytes': BIN.stat().st_size,
        'fixtures': {},
        'startup': measure_startup(),
        'cases': {},
    }
    for p in sorted(FIX.iterdir()):
        results['fixtures'][p.name] = {
            'bytes': p.stat().st_size,
            'lines': p.read_bytes().count(b'\n') + (0 if p.read_bytes().endswith(b'\n') else 1),
        }
    for name, argv, repeats in cases:
        print('case', name, flush=True)
        results['cases'][name] = run_case(argv, repeats)
    (RESULTS / 'bench.json').write_text(json.dumps(results, indent=2) + '\n')
    lines = [
        f'binary: {results["binary"]} ({results["binary_bytes"]} bytes)',
        f'startup (--version): median {results["startup"]["median_ms"]} ms '
        f'(min {results["startup"]["min_ms"]}, max {results["startup"]["max_ms"]}, n={results["startup"]["runs"]})',
        '',
        f'{"case":30} {"bytes":>9} {"lines":>7} {"captures":>8} {"read_ms":>8} {"parse_ms":>9} {"query_ms":>9} '
        f'{"total_ms":>9} {"rss_kb":>8} {"peak_rss":>8} {"err":>3} {"incr_ms":>8} {"chg_rng":>7} {"chg_B":>7}',
    ]
    for name, r in results['cases'].items():
        med = r['median']
        lines.append(
            f'{name:30} {r.get("bytes", 0):9d} {r.get("lines", 0):7d} {r.get("captures", 0):8d} '
            f'{med.get("read_ms", 0):8.4f} {med.get("parse_ms", 0):9.4f} {med.get("query_ms", 0):9.4f} '
            f'{med.get("total_ms", 0):9.4f} {med.get("rss_kb", 0):8.0f} {med.get("peak_rss_kb", 0):8.0f} '
            f'{"Y" if r.get("root_has_error") else "n":>3} '
            f'{med.get("incremental_ms", 0):8.4f} {r.get("changed_ranges", 0):7d} '
            f'{r.get("changed_bytes", 0):7d}'
        )
    text = '\n'.join(lines) + '\n'
    (RESULTS / 'bench.txt').write_text(text)
    print(text)
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
