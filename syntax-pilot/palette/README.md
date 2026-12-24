# M7-T25 Solarized token palette proposal (pilot)

This directory is an **offline proposal only**. It defines token colors for all
14 M7-T20 token classes in a Solarized dark theme and a Solarized light theme.
It does not modify `host-wayland/wayland-host.c`, the service protocol, or any
host/window behavior; M7-T18 host integration remains blocked on owner approval.

## Files

- `solarized_tokens.json` — data: backgrounds, 14-class mappings, optional
  style (`comment` is italic on both themes), source/provenance anchor, and the
  documented thresholds.
- `palette.py` — C/PTY-independent validator/renderer. It checks class coverage,
  unique colors, pairwise RGB distance, and WCAG 2.x contrast against every
  theme background, then writes `../results/palette.txt` (non-zero exit on any
  failure).
- `../palette_check.sh` — runs the validator and a negative control (a mutated
  low-contrast palette must fail).

Run from `syntax-pilot`:

```sh
./palette_check.sh
```

## Backgrounds and thresholds

- Dark background: M7-T12 `#1e1e1e`.
- Light code background: M7-T12 `#fdf6e3` (base3); light chrome/status/tab
  background: M7-T12 `#eee8d5` (base2). Each class is checked against both so
  tokens stay readable if drawn on either light surface.
- Minimum WCAG contrast for normal text: **3.5:1** (documented threshold from
  the task card; no exceptions are used). Light accents are shifted toward
  Solarized base03 (`#002b36`) in 30–35% mixes where the raw accent falls under
  3.5:1 on light surfaces; dark neutrals/tints are shifted toward base3 where
  needed. Raw accents that already pass on a theme are kept as M7-T12/Electron
  Trich palette hexes (`#268bd2`, `#2aa198`, `#859900`, `#b58900`, `#cb4b16`,
  `#dc322f`, `#d33682`, `#586e75`, `#657b83`, `#93a1a1`, `#e6e6e6`, `#c0c0c0`).
- Distinctness: every class has a unique hex per theme, and every pair of
  classes is at least **20.0** RGB Euclidean distance apart. The closest light
  pair is `plain` `#586e75` vs `comment` `#657b83` (23.1) and comment is also
  italic; the closest dark pair is `comment` `#93a1a1` vs `variable` `#7c8d91`
  (34.4). `regexp` uses Solarized violet `#6c71c4` from Electron Bred's
  `js/theme-solarized.js` shared Solarized colors.

The complete measured matrix (class, color, style, contrast vs each background,
minimum contrast, minimum distinctness) is emitted to `../results/palette.txt`.

## Semantic mapping summary

| Class | Dark | Light | Notes |
| --- | --- | --- | --- |
| plain | `#e6e6e6` | `#586e75` | M7-T12 primary text |
| comment | `#93a1a1` italic | `#657b83` italic | M7-T12 muted base tones |
| keyword | `#268bd2` | `#1b6ea3` | blue |
| string | `#859900` | `#5d7810` | green |
| number | `#b58900` | `#7f6d10` | yellow |
| type | `#2aa198` | `#1d7e7b` | cyan |
| function | `#cb4b16` | `#cb4b16` | orange |
| variable | `#7c8d91` | `#073642` | base00 tint / base02 |
| constant | `#d33682` | `#d33682` | magenta |
| regexp | `#6c71c4` | `#6c71c4` | Solarized violet |
| preprocessor | `#66abd7` | `#893267` | blue tint / magenta shade |
| meta | `#9899cd` | `#465892` | violet tint / violet shade |
| operator | `#c0c0c0` | `#425f68` | neutral punctuation/operators |
| error | `#dc322f` | `#dc322f` | red |

The palette deliberately does not claim host pixel validation; a future M7-T18
integration should render with the host palette table and confirm real display
readability. No host files were modified by this proposal.
