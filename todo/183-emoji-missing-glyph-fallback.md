# 183 — Missing-glyph emoji font fallback (color + monochrome)

Status: implemented 2026-12-27 on branch `agent/trich-buf-3` in worktree `trich`:
owner feedback that emojis render as empty square placeholders in native Trich
(primary DejaVu Sans Mono has no emoji glyphs). Added lazy fontconfig fallback
face resolution (color emoji families first, then charset match), premultiplied
BGRA color bitmap loading/scaling/caching and compositing, monochrome symbol
face fallback tinted with the text/span color, zero-width missing-marker skip,
and integration in normal/modeline/scaled text drawing. Default direct-font
startup path still skips fontconfig until a missing glyph is rendered.
Priority: p1
Area: host font fallback / emoji rendering / PPM + unit coverage
Verified against: main `6d9dbc6` (2026-12-27)
Touches: `host-wayland/{host_internal.h,host_platform.c,host_cache.c,host_render.c,wayland-host.c}`,
`host-wayland/tests/{209-emoji-fallback.sh,host_unit_tests.c}`,
`host-wayland/{README.md,TEST-COVERAGE.md}`.

## Change

- `host_fallback_resolve` (host_platform.c) caches codepoint→face/glyph and
  loads fallback faces lazily: explicit emoji families then fontconfig
  `FC_CHARSET` match, deduping the primary font; logs `info font_fallback`.
- `host_glyph_get_color`/`host_blit_color_glyph` (host_cache.c) select bitmap
  strikes, area-average BGRA strikes into the target cell box, cache color
  bitmap entries (`bgra`, `is_color`) and composite premultiplied BGRA.
- `host_draw_fallback_glyph` (host_render.c) draws missing codepoints in
  `draw_text_run_ex`, `draw_text_run_modeline` and `draw_text_run_scaled`,
  fitting color emoji into the logical 2-cell box and skipping zero-width
  missing markers; built-in ツ vector fallback remains unchanged.

## Verification

- `make -C host-wayland -j4` PASS
- `host-wayland/build/host-unit-tests` PASS (`checks=3747 failures=0`)
- `host-wayland/tests/209-emoji-fallback.sh` PASS (container DejaVu Sans
  fallback; also PASS with `FONTCONFIG_FILE` exposing downloaded
  Noto Color Emoji: color=1 path=...; visual PPM check showed color emoji)
- `tests/100-shrug.sh`, `tests/142-markdown-viewer.sh` PASS
- `tests/209-emoji-fallback.sh` with color font: `emoji fallback ink cells=339/337`
