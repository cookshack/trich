# 179 — Bottom-anchored Code prompt/steer panel border on top edge (Bred)

Status: implemented 2026-12-27 on branch `agent/trich-code-prompt-top-border`: `draw_prompt_panel` draws its single `prompt_border` line at the panel top edge for `host_prompt_panel_bottom_kind` (`code-prompt`/`code-steer`) like Bred `.code-prompt-w { border-top }`, keeping the bottom-edge border for top-anchored prompt panels. Updated README prompt-panel docs and test 167 PPM assertions for the Code prompt top border/no bottom border.
Priority: p1
Area: host Code prompt panel border / tests+docs
Verified against: main `e61e7dc` (2026-12-27)
Touches: `host-wayland/{host_render.c (draw_prompt_panel only),README.md,tests/167-prompt-panel.sh}`.

## Goal

Owner feedback: the code prompt in the Code buffer should have a border at the top, like Bred.

## Change

- `draw_prompt_panel`: when `host_prompt_panel_bottom_kind(h)` (code-prompt/code-steer anchored to pane bottom), paint the single `prompt_border` strip at `g.y0..g.y0+s` instead of `g.y1-s..g.y1`; top-anchored prompt panels keep their bottom border.
- README prompt panel docs updated; `tests/167-prompt-panel.sh` kinds run now captures PPM steps and checks the code-prompt panel top row is `prompt_border` full width and bottom row has no border.

## Verification

- `make -C host-wayland trich-host` PASS
- `tests/167-prompt-panel.sh` PASS
- `tests/156-code-enter-prompt.sh`, `tests/111-code-prompt-history.sh`, `tests/061-m6-code.sh` PASS
- `host-unit-tests` 3737/0 PASS
