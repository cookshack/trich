#!/usr/bin/env python3
"""M7-T25 Solarized dark/light token palette check (pilot; no host code).

Reads palette/solarized_tokens.json, validates all 14 token classes on both
themes, computes WCAG 2.x contrast against each theme background (primary +
secondary chrome), and checks pairwise RGB distinctness. Writes a human-readable
matrix to results/palette.txt on success; exits non-zero if any class falls
below the documented threshold or any invariant fails.
"""
import argparse
import json
import math
import sys
from itertools import combinations
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_DATA = ROOT / 'palette' / 'solarized_tokens.json'
DEFAULT_OUT = ROOT / 'results' / 'palette.txt'
CLASSES = [
    'plain', 'comment', 'keyword', 'string', 'number', 'type', 'function',
    'variable', 'constant', 'regexp', 'preprocessor', 'meta', 'operator', 'error',
]
STYLES = {'normal', 'italic', 'bold', 'italic-bold'}
REQUIRED_BACKGROUNDS = {
    'dark': {'primary': '#1e1e1e', 'extra': []},
    'light': {'primary': '#fdf6e3', 'extra': ['#eee8d5']},
}


def parse_hex(value, where):
    if not isinstance(value, str) or len(value) != 7 or not value.startswith('#'):
        raise ValueError(f'{where}: expected #rrggbb, got {value!r}')
    try:
        rgb = tuple(int(value[i:i + 2], 16) for i in (1, 3, 5))
    except ValueError:
        raise ValueError(f'{where}: invalid hex {value!r}')
    return rgb


def relative_luminance(rgb):
    def channel(v):
        c = v / 255.0
        return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4

    r, g, b = rgb
    return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b)


def contrast_ratio(rgb1, rgb2):
    l1 = relative_luminance(rgb1)
    l2 = relative_luminance(rgb2)
    hi, lo = max(l1, l2), min(l1, l2)
    return (hi + 0.05) / (lo + 0.05)


def rgb_distance(rgb1, rgb2):
    return math.sqrt(sum((a - b) ** 2 for a, b in zip(rgb1, rgb2)))


def validate(data):
    errors = []
    if data.get('classes') != CLASSES:
        errors.append('classes must list the 14 token classes in canonical order')
    threshold = data.get('threshold_normal')
    min_dist = data.get('min_rgb_distance')
    if not isinstance(threshold, (int, float)) or threshold <= 0:
        errors.append('threshold_normal must be a positive number')
        threshold = 0.0
    if not isinstance(min_dist, (int, float)) or min_dist < 0:
        errors.append('min_rgb_distance must be a non-negative number')
        min_dist = 0.0
    bgs = data.get('backgrounds')
    if not isinstance(bgs, dict) or set(bgs) != {'dark', 'light'}:
        errors.append('backgrounds must define dark and light themes')
        return errors, []
    for theme in ('dark', 'light'):
        spec = bgs.get(theme, {})
        if spec.get('primary') != REQUIRED_BACKGROUNDS[theme]['primary']:
            errors.append(f'{theme}: primary background must be '
                          f'{REQUIRED_BACKGROUNDS[theme]["primary"]}')
        if spec.get('extra', []) != REQUIRED_BACKGROUNDS[theme]['extra']:
            errors.append(f'{theme}: extra backgrounds must be '
                          f'{REQUIRED_BACKGROUNDS[theme]["extra"]}')
    themes = data.get('themes')
    if not isinstance(themes, dict) or set(themes) != {'dark', 'light'}:
        errors.append('themes must define dark and light')
        return errors, []
    reports = []
    for theme in ('dark', 'light'):
        bg_spec = bgs[theme]
        bg_hexes = [bg_spec['primary'], *bg_spec.get('extra', [])]
        try:
            bg_rgbs = [(h, parse_hex(h, f'backgrounds.{theme}')) for h in bg_hexes]
        except ValueError as exc:
            errors.append(str(exc))
            continue
        tokens = themes[theme]
        if not isinstance(tokens, dict):
            errors.append(f'themes.{theme} must be an object')
            continue
        if set(tokens) != set(CLASSES):
            missing = sorted(set(CLASSES) - set(tokens))
            extra = sorted(set(tokens) - set(CLASSES))
            errors.append(f'themes.{theme}: class mismatch missing={missing} extra={extra}')
            continue
        rows = []
        seen_colors = {}
        for cls in CLASSES:
            spec = tokens[cls]
            if not isinstance(spec, dict):
                errors.append(f'{theme}.{cls}: expected object')
                continue
            try:
                rgb = parse_hex(spec.get('color'), f'{theme}.{cls}.color')
            except ValueError as exc:
                errors.append(str(exc))
                continue
            style = spec.get('style', 'normal')
            if style not in STYLES:
                errors.append(f'{theme}.{cls}: invalid style {style!r}')
            anchor = spec.get('anchor', '')
            if not isinstance(anchor, str) or not anchor:
                errors.append(f'{theme}.{cls}: missing anchor provenance')
            ratios = []
            for bg_hex, bg_rgb in bg_rgbs:
                ratio = contrast_ratio(rgb, bg_rgb)
                ratios.append((bg_hex, ratio))
                if ratio < threshold:
                    errors.append(
                        f'{theme}.{cls} {spec.get("color")} contrast {ratio:.2f}:1 '
                        f'vs {bg_hex} below threshold {threshold:.2f}:1')
            if spec.get('color') in seen_colors:
                errors.append(f'{theme}: duplicate color {spec.get("color")} '
                              f'for {seen_colors[spec.get("color")]} and {cls}')
            seen_colors[spec.get('color')] = cls
            rows.append({
                'class': cls,
                'color': spec.get('color'),
                'style': style,
                'anchor': anchor,
                'ratios': ratios,
                'rgb': rgb,
            })
        # Pairwise distinctness (documented RGB Euclidean distance check).
        min_pair = None
        for a, b in combinations(rows, 2):
            d = rgb_distance(a['rgb'], b['rgb'])
            if d < min_dist:
                errors.append(
                    f'{theme}: {a["class"]} {a["color"]} and {b["class"]} '
                    f'{b["color"]} RGB distance {d:.1f} below {min_dist:.1f}')
            if min_pair is None or d < min_pair[0]:
                min_pair = (d, a['class'], b['class'])
        reports.append({
            'theme': theme,
            'backgrounds': bg_rgbs,
            'rows': rows,
            'min_pair': min_pair,
        })
    return errors, reports


def render(data, reports):
    threshold = data['threshold_normal']
    min_dist = data['min_rgb_distance']
    lines = [
        'M7-T25 Solarized dark/light token palette proposal (pilot; not integrated)',
        '=' * 76,
        f'data: palette/solarized_tokens.json (threshold_normal={threshold:.2f}:1 WCAG, '
        f'min RGB distance={min_dist:.1f})',
        'Every token class is checked against each theme background; no contrast '
        'exception is granted.',
        '',
    ]
    for rep in reports:
        theme = rep['theme']
        bg_spec = data['backgrounds'][theme]
        bg_hexes = ' '.join(h for h, _ in rep['backgrounds'])
        lines.append(f'{theme.upper()} theme (backgrounds: {bg_hexes})')
        lines.append(f'{"class":13} {"color":8} {"style":11} '
                     + ' '.join(f'{h:>9}' for h, _ in rep['backgrounds'])
                     + '  anchor')
        for row in rep['rows']:
            ratios = ' '.join(f'{r:8.2f}:1' for _, r in row['ratios'])
            lines.append(
                f'{row["class"]:13} {row["color"]:8} {row["style"]:11} {ratios}  {row["anchor"]}')
        min_ratio_row = None
        for row in rep['rows']:
            for bg_hex, ratio in row['ratios']:
                if min_ratio_row is None or ratio < min_ratio_row[0]:
                    min_ratio_row = (ratio, row['class'], row['color'], bg_hex)
        d, a, b = rep['min_pair']
        lines.append(
            f'min contrast: {min_ratio_row[0]:.2f}:1 ({min_ratio_row[1]} '
            f'{min_ratio_row[2]} vs {min_ratio_row[3]}); '
            f'min distinct distance: {d:.1f} RGB ({a} vs {b})')
        lines.append('')
    lines.extend([
        'Summary: PASS',
        '  - all 14 classes present in both themes, unique hex per theme, '
        'pairwise RGB distance >= threshold',
        f'  - every token class contrast >= {threshold:.2f}:1 against dark #1e1e1e, '
        'light #fdf6e3 and light chrome #eee8d5',
        '  - palette is a proposal only: host-wayland/wayland-host.c is untouched; '
        'M7-T18 remains blocked on owner approval',
        '',
    ])
    return '\n'.join(lines)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--data', type=Path, default=DEFAULT_DATA)
    ap.add_argument('--out', type=Path, default=DEFAULT_OUT)
    ap.add_argument('--quiet', action='store_true')
    args = ap.parse_args(argv)
    try:
        data = json.loads(args.data.read_text(encoding='utf-8'))
    except (OSError, json.JSONDecodeError) as exc:
        print(f'palette: cannot read {args.data}: {exc}', file=sys.stderr)
        return 2
    errors, reports = validate(data)
    if errors:
        for err in errors:
            print(f'palette: FAIL: {err}', file=sys.stderr)
        return 1
    text = render(data, reports)
    try:
        args.out.parent.mkdir(parents=True, exist_ok=True)
        args.out.write_text(text, encoding='utf-8')
    except OSError as exc:
        print(f'palette: cannot write {args.out}: {exc}', file=sys.stderr)
        return 2
    if not args.quiet:
        print(text, end='')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
