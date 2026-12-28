# 194 — Surface palette hierarchy for modern/extended themes

Status: implemented 2026-12-28 on branch `agent/trich-surface-palettes`:
owner reported the added themes had hard-to-see layout fills (Bred/Solarized
make filled surfaces obvious; official modern surface layers often differ by
only a few RGB steps and several roles collapsed to the same color). Added a
perceptual surface hierarchy for non-Solarized palettes.
Priority: p1
Area: syntax palette UI surfaces / host theme visibility / palette checks
Verified against: main `b1f1dbd` (2026-12-28)
Touches: `syntax/palette/{palette_data.h,palette_ui.json,check_palette.py}`, `syntax/README.md`, `host-wayland/{README.md,TEST-COVERAGE.md,host_assist.c,host_render.c,tests/155-color-themes.sh,tests/166-modified-on-disk-popup.sh,tests/167-prompt-panel.sh,tests/176-assist-spacing-headers.sh,tests/187-output-footer-modeline.sh,tests/197-modeline-fill.sh}`.

## Change

- Kept Solarized dark/light bytes/tokens untouched as the legacy reference;
  updated all 14 modern/extended palettes (IDs/families/names unchanged) with
  derived UI surfaces:
  - `status_bg`/`tab_bg`/`overlay_bg`/`gutter_bg`: clear chrome fill step
    (dark lighter, light darker) capped so existing secondary text contrast
    thresholds still pass;
  - `prompt_bg`: accent-tinted distinct field fill (dark ~1.28 contrast,
    light ~1.16+ with chroma-retention target) never equal to background or
    status;
  - `selection_bg`/`dir_selected_bg`/`code_selected_bg`/`tab_bg_focused`/
    `overlay_selected_bg`: accent-tinted selection wash (dark ~1.62, light
    ~1.36, capped for body-text legibility);
  - `diff_add_bg`/`diff_del_bg`/`diff_replace_bg`: hue-preserving semantic
    washes; `gutter_border` derived from status/text_dim.
- `syntax/palette/check_palette.py` enforces surface contrast floors from
  canvas, non-collapsed status/prompt, surface distances, dark/light chrome
  elevation direction, and `text_primary` contrast on status/prompt/overlay/
  selection; thresholds live in `palette_ui.json`.
- Updated Modern dark/light docs table/prose, comments, and hardcoded
  modern palette probes in affected host tests.

## Verification

- `syntax/host_bridge_check.sh` PASS (palette parity/contrast/surface checks)
- `host-wayland/tests/run.sh` 155/166/167/176/177/187/197/202 PASS
- `host-wayland/build/host-unit-tests` 3816/0 PASS
