# 185 — Code busy status strip uses the 🌊 wave emoji

Status: implemented 2026-12-27 on branch `agent/trich-code-busy-emoji` in
worktree `trich`: owner asked for the wave emoji 🌊 in Code buffers instead of
the old procedural wave lines. `host_code_draw_status_row` now draws UTF-8
U+1F30A through the normal text renderer (2-cell logical width) with the theme
blue `SYN_TYPE` tint, so color emoji fonts render the real colored 🌊 via the
missing-glyph fallback added in 183, and monochrome/primary fallback remains
theme-blue. Output-view footer busy wave icon is unchanged.
Priority: p1
Area: host Code busy status strip / emoji rendering / PPM coverage
Verified against: main `4c9d243` (2026-12-27)
Touches: `host-wayland/{host_render.c,tests/204-code-busy-wave.sh,README.md,TEST-COVERAGE.md}`.

## Change

- Removed `host_output_icon_draw(..., "wave", ...)` from the Code status row.
- Draw `🌊` (U+1F30A) at `text_x0` on the busy baseline with the existing
  status-row clipping and theme blue accent.
- Extended `tests/204-code-busy-wave.sh` to accept the color-emoji fallback
  path when a color emoji font is present while keeping theme-blue checks for
  minimal-font/monochrome fallback.

## Verification

- `make -C host-wayland -j4` PASS
- `tests/204-code-busy-wave.sh` PASS (minimal container fonts: monochrome/
  primary blue glyph path; with local Noto Color Emoji via `FONTCONFIG_FILE`:
  color emoji path, ink=205, blueDominant=675/141)
- Visual PPM check confirmed the colored 🌊 in the Code busy status row.
