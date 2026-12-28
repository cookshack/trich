#!/usr/bin/env python3
"""Validate host/syntax palette C dumps against JSON metadata.

Used by host_bridge_check.sh and acceptance_check.sh:
  check_palette.py C_TOKENS_DUMP C_UI_DUMP PALETTE_DIR
"""
import json
import math
import sys
from itertools import combinations
from pathlib import Path


def parse_c_tokens(path):
    themes = {}
    for raw in Path(path).read_text(encoding='utf-8').splitlines():
        parts = raw.split()
        if len(parts) == 3 and parts[1] in ('bg', 'extra'):
            theme, kind, color = parts
            rec = themes.setdefault(theme, {'bg': [], 'extra': [], 'classes': {}})
            if kind == 'bg':
                rec['bg'].append(color)
            else:
                rec['extra'].append(color)
        elif len(parts) == 4 and parts[2].startswith('#'):
            theme, cls, color, flag = parts
            assert flag.startswith('italic='), raw
            rec = themes.setdefault(theme, {'bg': [], 'extra': [], 'classes': {}})
            rec['classes'][cls] = (color, int(flag.split('=', 1)[1]))
        else:
            raise AssertionError('bad C token dump line: ' + raw)
    return themes


def parse_c_ui(path):
    meta = {}
    ui = {}
    lex = {}
    for raw in Path(path).read_text(encoding='utf-8').splitlines():
        p = raw.split()
        if p[0] == 'palette':
            name = p[1]
            meta[name] = dict(x.split('=', 1) for x in p[2:])
            ui[name] = {}
            lex[name] = {}
        elif p[0] == 'ui':
            ui[p[1]][p[2]] = p[3]
        elif p[0] == 'lex':
            lex[p[1]][p[2]] = p[3]
        else:
            raise AssertionError('bad C UI dump line: ' + raw)
    return meta, ui, lex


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


def check_tokens(c_path, palette_dir):
    errors = []
    stats = {}
    c_themes = parse_c_tokens(c_path)
    files = [
        ('solarized_tokens.json', ('dark', 'light')),
        ('modern_tokens.json', ('modern-dark', 'modern-light')),
        ('themes_tokens.json', (
            'gruvbox-dark', 'gruvbox-light',
            'catppuccin-mocha', 'catppuccin-latte',
            'nord-dark', 'nord-light',
            'tokyo-night', 'tokyo-day',
            'kanagawa-wave', 'kanagawa-lotus',
            'everforest-dark', 'everforest-light',
        )),
    ]
    for fname, themes in files:
        data = json.loads((palette_dir / fname).read_text(encoding='utf-8'))
        classes = data['classes']
        threshold = data['threshold_normal']
        min_dist = data['min_rgb_distance']
        for theme in themes:
            if theme not in c_themes:
                errors.append(f'{fname}: missing C theme {theme}')
                continue
            rec = c_themes[theme]
            spec = data['backgrounds'][theme]
            if rec['bg'] != [spec['primary']]:
                errors.append(f'{theme} C primary background mismatch: {rec["bg"]}')
            if rec['extra'] != spec.get('extra', []):
                errors.append(f'{theme} C extra background mismatch: {rec["extra"]}')
            got = rec['classes']
            if list(got.keys()) != classes:
                errors.append(f'{theme} C classes order/set mismatch: {list(got.keys())}')
                continue
            bgs = [parse_hex(spec['primary'])] + [parse_hex(x) for x in spec.get('extra', [])]
            seen = {}
            rgb_rows = []
            min_c = 99.0
            min_d = 999.0
            for cls in classes:
                spec_cls = data['themes'][theme][cls]
                exp_color = spec_cls['color']
                exp_italic = 1 if 'italic' in spec_cls.get('style', 'normal') else 0
                color, italic = got.get(cls, (None, None))
                if color != exp_color:
                    errors.append(f'{theme}.{cls} color C={color} JSON={exp_color}')
                if italic != exp_italic:
                    errors.append(f'{theme}.{cls} italic C={italic} JSON={exp_italic}')
                if color is None:
                    continue
                rgb = parse_hex(color)
                if color in seen:
                    errors.append(f'{theme}: duplicate color {color} ({seen[color]}, {cls})')
                seen[color] = cls
                for bg in bgs:
                    ratio = contrast(rgb, bg)
                    min_c = min(min_c, ratio)
                    if ratio < threshold:
                        errors.append(f'{theme}.{cls} contrast {ratio:.2f} < {threshold}')
                rgb_rows.append((cls, color, rgb))
            for (ca, _xa, ra), (cb, _xb, rb) in combinations(rgb_rows, 2):
                d = dist(ra, rb)
                min_d = min(min_d, d)
                if d < min_dist:
                    errors.append(f'{theme}: {ca}/{cb} distance {d:.1f} < {min_dist}')
            if 'body_text_min_contrast' in data:
                body_min = data['body_text_min_contrast']
                ratio = contrast(parse_hex(data['themes'][theme]['plain']['color']),
                                 parse_hex(spec['primary']))
                if ratio < body_min:
                    errors.append(f'{theme}.plain body contrast {ratio:.2f} < {body_min}')
            stats[theme] = (min_c, min_d)
    return errors, stats


def check_ui(c_ui, palette_dir):
    errors = []
    meta, ui, lex = parse_c_ui(c_ui)
    data = json.loads((palette_dir / 'palette_ui.json').read_text(encoding='utf-8'))
    body_t = data['threshold_body']
    sec_t = data['threshold_secondary']
    accent_t = data['threshold_accent']
    modern_body_target = data['threshold_modern_body_target']
    modern_sec_t = data['threshold_modern_secondary']
    modern_accent_t = data['threshold_modern_accent']
    min_dist = data['min_rgb_distance']
    if set(meta) != set(data['palettes']):
        errors.append(f'UI palette set mismatch: C={sorted(meta)} JSON={sorted(data["palettes"])}')
    ui_stats = {}
    for name, spec in data['palettes'].items():
        if name not in meta or name not in ui or name not in lex:
            errors.append(f'UI palette missing in C dump: {name}')
            continue
        for k in ('canonical_id', 'family', 'mode'):
            if meta[name].get(k) != spec[k]:
                errors.append(f'{name} metadata {k} C={meta[name].get(k)} JSON={spec[k]}')
        if ui[name] != spec['ui']:
            for k in sorted(set(ui[name]) | set(spec['ui'])):
                if ui[name].get(k) != spec['ui'].get(k):
                    errors.append(f'{name}.ui.{k} C={ui[name].get(k)} JSON={spec["ui"].get(k)}')
        if lex[name] != spec['lexical']:
            for k in sorted(set(lex[name]) | set(spec['lexical'])):
                if lex[name].get(k) != spec['lexical'].get(k):
                    errors.append(f'{name}.lexical.{k} C={lex[name].get(k)} JSON={spec["lexical"].get(k)}')
        u = spec['ui']
        bg = parse_hex(u['background'])
        cursor_rgb = parse_hex(u['cursor'])
        active_rgb = parse_hex(u['active_line'])
        gutter_active_rgb = parse_hex(u['gutter_active_fg'])
        dim_rgb = parse_hex(u['active_line_dim'])
        selection_rgb = parse_hex(u['selection_bg'])
        if active_rgb != cursor_rgb:
            errors.append(f'{name}.ui.active_line {u["active_line"]} != '
                          f'cursor {u["cursor"]}')
        # Todo 164: active-line underline and cursor share the focused
        # current-line gutter number's orange accent token.
        if cursor_rgb != gutter_active_rgb:
            errors.append(f'{name}.ui.cursor {u["cursor"]} != '
                          f'gutter_active_fg {u["gutter_active_fg"]}')
        if active_rgb != gutter_active_rgb:
            errors.append(f'{name}.ui.active_line {u["active_line"]} != '
                          f'gutter_active_fg {u["gutter_active_fg"]}')
        # Inactive pane underline: cursor hue blended 40% over background
        # (Bred-like dimmed point-current highlight on non-current panes).
        expect_dim = tuple(int(round(float(b) + 0.4 * (float(c) - float(b))))
                           for b, c in zip(bg, cursor_rgb))
        if dim_rgb != expect_dim:
            errors.append(f'{name}.ui.active_line_dim {u["active_line_dim"]} '
                          f'!= 40% cursor over background #%02x%02x%02x' % expect_dim)
        if contrast(cursor_rgb, bg) < 3.0:
            errors.append(f'{name}.ui focused underline contrast '
                          f'{contrast(cursor_rgb, bg):.2f} < 3.0')
        # The 40% orange blend is fixed by the active_line_dim relation; on
        # Solarized dark (#582e33 over #002b36) it legitimately measures
        # ~1.325:1. The floor is 1.3:1 for this decorative inactive underline
        # (not a text/security contrast check); record the measured value in
        # the PASS summary below.
        if contrast(dim_rgb, bg) < 1.3:
            errors.append(f'{name}.ui inactive underline contrast '
                          f'{contrast(dim_rgb, bg):.3f} < 1.3')
        if contrast(cursor_rgb, dim_rgb) < 2.0:
            errors.append(f'{name}.ui focused/inactive underline contrast '
                          f'{contrast(cursor_rgb, dim_rgb):.2f} < 2.0')
        if dist(dim_rgb, bg) < min_dist or \
                dist(dim_rgb, selection_rgb) < min_dist or \
                dist(cursor_rgb, dim_rgb) < min_dist:
            errors.append(f'{name}.ui active-line dim/focused/background/'
                          'selection distinctness below min_rgb_distance')
        modern = spec['family'] == 'modern'
        body_floor = modern_body_target if modern else body_t
        sec_floor = modern_sec_t if modern else sec_t
        accent_floor = modern_accent_t if modern else accent_t
        body_min = min(contrast(parse_hex(u[k]), bg)
                       for k in ('text_primary', 'text_emph'))
        if body_min < body_floor:
            errors.append(f'{name}.ui body contrast {body_min:.2f} < {body_floor}')
        sec_min = 99.0
        for k, base in (('text_dim', u['background']),
                        ('tab_text', u['tab_bg']),
                        ('gutter_fg', u['gutter_bg'])):
            r = contrast(parse_hex(u[k]), parse_hex(base))
            sec_min = min(sec_min, r)
            if r < sec_floor:
                errors.append(f'{name}.ui.{k} contrast {r:.2f} < {sec_floor}')
        accent_min = 99.0
        dir_keys = ('dir_dir', 'dir_file', 'dir_link', 'dir_link_broken')
        for k in dir_keys + ('gutter_active_fg',):
            base = bg if k.startswith('dir_') else parse_hex(u['gutter_active_bg'])
            r = contrast(parse_hex(u[k]), base)
            accent_min = min(accent_min, r)
            if r < accent_floor:
                errors.append(f'{name}.ui.{k} contrast {r:.2f} < {accent_floor}')
        rows = [(k, parse_hex(u[k])) for k in dir_keys]
        for (ka, ra), (kb, rb) in combinations(rows, 2):
            d = dist(ra, rb)
            if d < min_dist:
                errors.append(f'{name}.ui {ka}/{kb} distance {d:.1f} < {min_dist}')
        if modern and spec['mode'] == 'light':
            r, g, b = bg
            if max(r, g, b) - min(r, g, b) > 8 or min(r, g, b) < 235 or \
                    parse_hex('#fdf6e3') == bg:
                errors.append(f'{name}.ui.background {u["background"]} is not neutral non-cream')
        # Surface hierarchy: structural fills must read clearly against the
        # canvas (and the field/selection must not collapse onto chrome).
        scfg = data.get('surface_min_contrast') or {}
        dcfg = data.get('surface_min_distance') or {}
        mode = spec['mode']
        for role in ('status_bg', 'prompt_bg'):
            floor = (scfg.get(role) or {}).get(mode)
            if floor is None:
                continue
            ratio = contrast(parse_hex(u[role]), bg)
            if ratio < floor:
                errors.append(f'{name}.ui.{role} surface contrast '
                              f'{ratio:.2f} < {floor}')
        sel_floor = ((scfg.get('selection_bg') or {}).get(mode)
                     if isinstance(scfg.get('selection_bg'), dict)
                     else scfg.get('selection_bg'))
        if sel_floor is not None:
            for role in ('selection_bg', 'dir_selected_bg',
                         'code_selected_bg', 'overlay_selected_bg'):
                ratio = contrast(parse_hex(u[role]), bg)
                if ratio < sel_floor:
                    errors.append(f'{name}.ui.{role} surface contrast '
                                  f'{ratio:.2f} < {sel_floor}')
        if u['status_bg'] == u['background'] or \
                u['prompt_bg'] == u['background'] or \
                u['prompt_bg'] == u['status_bg']:
            errors.append(f'{name}.ui status/prompt surface collapsed')
        for ka, kb, key in (('status_bg', 'prompt_bg', 'status_prompt'),
                            ('prompt_bg', 'selection_bg', 'prompt_selection')):
            floor = dcfg.get(key)
            if floor is None:
                continue
            d = dist(parse_hex(u[ka]), parse_hex(u[kb]))
            if d < floor:
                errors.append(f'{name}.ui {ka}/{kb} surface distance '
                              f'{d:.1f} < {floor}')
        # Dark chrome elevates (lighter than canvas); light chrome recedes
        # (darker than canvas). Solarized remains the legacy reference pair.
        if mode == 'dark' and lum(parse_hex(u['status_bg'])) <= lum(bg):
            errors.append(f'{name}.ui dark status_bg not lighter than background')
        if mode == 'light' and lum(parse_hex(u['status_bg'])) >= lum(bg):
            errors.append(f'{name}.ui light status_bg not darker than background')
        # Body/primary UI text must remain legible on structural surfaces too.
        for role in ('status_bg', 'prompt_bg', 'overlay_bg', 'selection_bg'):
            ratio = contrast(parse_hex(u['text_primary']), parse_hex(u[role]))
            if ratio < sec_floor:
                errors.append(f'{name}.ui text_primary on {role} contrast '
                              f'{ratio:.2f} < {sec_floor}')
        active_contrast = contrast(cursor_rgb, bg)
        dim_contrast = contrast(dim_rgb, bg)
        ui_stats[name] = (body_min, sec_min, accent_min,
                          active_contrast, dim_contrast)
    return errors, ui_stats


def main():
    if len(sys.argv) < 4:
        print('usage: check_palette.py C_TOKENS C_UI PALETTE_DIR', file=sys.stderr)
        return 2
    c_tokens, c_ui, pdir = sys.argv[1], sys.argv[2], Path(sys.argv[3])
    errors, tstats = check_tokens(c_tokens, pdir)
    uerrors, ustats = check_ui(c_ui, pdir)
    errors += uerrors
    if errors:
        for e in errors:
            print('palette: FAIL:', e, file=sys.stderr)
        return 1
    parts = [f'{k}_min_contrast={v[0]:.2f}' for k, v in sorted(tstats.items())]
    parts += [f'{k}_min_dist={v[1]:.1f}' for k, v in sorted(tstats.items())]
    for k, v in sorted(ustats.items()):
        parts.append(f'{k}_ui_body/sec/accent/active/dim='
                     f'{v[0]:.2f}/{v[1]:.2f}/{v[2]:.2f}/{v[3]:.2f}/{v[4]:.3f}')
    print('palette: PASS JSON parity + WCAG contrast/distinctness + '
          'active-line=cursor=gutter_active_fg/dim-cursor relations '
          '(14 classes x %d palettes + UI/lexical metadata) ' % len(ustats) +
          ' '.join(parts))
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
