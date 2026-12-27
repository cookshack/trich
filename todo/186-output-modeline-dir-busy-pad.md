# 186 — Shell/compile output modeline pad between dir and exit code

Status: implemented 2026-12-27 on branch `agent/trich-sci-modeline-pad`: `host_modeline_layout_right` now reserves Bred's 0.5rem (8 logical px) gap between the editable output directory segment and the busy/exit status code instead of 2 logical px; added geometry assertion in `tests/187-output-footer-modeline.sh` and README note.
Priority: p1
Area: host output modeline layout / tests+docs
Verified against: main `e3d111b` (2026-12-27)
Touches: `host-wayland/{host_render.c,README.md,tests/187-output-footer-modeline.sh}`.

## Goal

Owner feedback: in scib buffer modeline there should be a pad between the dir and the exit code.

## Change

- `host_modeline_layout_right`: dir right edge sits `8*s` (0.5rem logical) left of `busy_x`, matching Bred `.edMl-dir`/`.ml-busy` 0.5rem separation.
- `tests/187-output-footer-modeline.sh`: asserts `busy_x - (dir_x + dir_w) >= 8` when both are visible across narrow/tiny/split/windowed/no-tab layouts.

## Verification

- `make -C host-wayland all` PASS
- `tests/187-output-footer-modeline.sh`, `tests/192-output-editable.sh`, host-unit PASS
