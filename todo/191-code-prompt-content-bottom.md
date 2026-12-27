# 191 — Code prompt/steer panel follows content bottom (Bred parity)

Status: implemented 2026-12-28 on branch `agent/trich-code-prompt-content-bottom`
Priority: p1
Area: Code prompt/steer panel layout
Verified against: main `7d567e9` (2026-12-28)
Touches: `host-wayland/{host_commands.c,host_render.c,host_internal.h,README.md,tests/167-prompt-panel.sh}`.

## Goal

Owner: Code mode prompt was pinned at the bottom of the pane, but should sit at
the bottom of the content like Bred.

## Change

- `host_prompt_panel_geom`: for `code-prompt`/`code-steer` bottom panels,
  when the active Code entry's transcript row count fits inside the reserved
  content rows, anchor `y` directly under the last content row (including the
  Code status/under-bar row) and leave the remaining pane rows below the
  panel. When the transcript overflows, keep the panel pinned to the pane
  bottom so the transcript scrolls above it (Bred `.code-prompt-w` following
  `.code-w` in a flex column).
- Additive `host_prompt_panel` fields `anchor=top|pane|content` and
  `anchor_rows=...`.
- `tests/167-prompt-panel.sh`: short Code transcript asserts content-bottom
  panel geometry; added tall-transcript case asserting pane-bottom anchoring.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` PASS
- `tests/167-prompt-panel.sh`, `111-code-prompt-history.sh`,
  `156-code-enter-prompt.sh` PASS
