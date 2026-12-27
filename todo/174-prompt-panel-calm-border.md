# 174 — Prompt panels: fill-only text entry, single bottom border (Bred-style)

Status: implemented 2026-12-27 on branch `agent/trich-prompt-borders` in worktree `trich` (awaiting lead merge): removed the accent `prompt_border` strips around the prominent prompt panel input row and the header's `pane_divider` line; input row is marked by its distinct `prompt_bg` fill alone and the panel has a single `prompt_border` line along its bottom edge; cursor/text padding, geometry/log fields, content shift and pointer hit unchanged; updated README prompt-panel docs and extended `tests/167-prompt-panel.sh` PPM assertions (no accent border pixels in input row, single full-width bottom border, no header divider).
Priority: p1
Area: host prompt panel presentation / input entry borders / tests+docs
Verified against: main `2b6fb57` (2026-12-27)
Touches: `host-wayland/{host_render.c (draw_prompt_panel only),README.md,tests/167-prompt-panel.sh}`; no logic-go service/PROTOCOL/geometry/log/palette changes.
Conflicts: none active; `draw_prompt_panel` only.

## Goal

Owner feedback: the borders around the text entry in prompts (e.g. Compile) are too loud. In Bred there is just a single border on the bottom of the entire prompt; the text entry is clear enough because it has a bg color.

## Current state

`host_render.c` `draw_prompt_panel()` drew `prompt_border` accent strips on the input row's top, bottom and left edges plus a `pane_divider` line under the header, in addition to the single `prompt_border` line at the bottom of the whole panel. Other inline prompts (goto-line band, y/n confirm) already have a single bottom border.

## Change

- Removed the three input-row `prompt_border` fills; keep the full-width `prompt_bg` fill (`host_prompt_panel_input_fill`).
- Removed the header `pane_divider` line; header uses its `status_bg` fill.
- Kept the single `prompt_border` line at `g.y1 - s` (bottom of entire panel).
- Replaced border-based clip/cursor inset with a same-value `pad = 2 * s` constant so cursor position, clip and all logged geometry are unchanged.
- README prompt-panel section now documents fill-only input and single bottom border.
- `tests/167-prompt-panel.sh`: added PPM assertions that the input row (excluding the panel's bottom border row) has no `prompt_border` pixels, the panel bottom row is a full-width `prompt_border` line, and the header has no divider.

## Verification

- `make -C host-wayland all` PASS
- `tests/167-prompt-panel.sh` PASS twice (including new PPM border assertions)
- `tests/086-open-prompts.sh`, `111-code-prompt-history.sh`, `115-overlay-clicks.sh`, `156-code-enter-prompt.sh`, `183-cu-open-file-at-point.sh`, `097-yn-prompt.sh` PASS
- `build/host-unit-tests` PASS (3737 checks, 0 failures)
