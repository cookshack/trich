# 218 — Remove Assist Lane metadata row; color active lane highlight

Status: implemented 2026-12-29 on branch `agent/trich-assist-active-color`
Priority: p1
Area: host Assist sidebar Code metadata + active lane highlight color
Verified against: main `f4c20f9` (2026-12-29)
Touches: `host-wayland/{host_assist.c,README.md,tests/207-code-main-tab.sh}`.

## Problem

Owner feedback: the `Lane:` metadata line repeats which Main/sub lane is active
(already shown by the highlighted lane row), and the active-lane highlight
should use one of the palette colors instead of `text_emph`.

## Change

- Removed `Session`/`Lane` metadata? No: removed only the derived `Lane: ...`
  row from Code Assist; `Session: <id>` remains.
- Active Code lane leading name and right-aligned state mark now use
  `pal->pane_focus_border` (focused-pane blue) instead of `pal->text_emph`;
  description remains `text_primary`.
- Updated 207 Code lane colour assertion and host README.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 207-code-main-tab.sh --only 243-code-subagents-filter.sh --only 120-assist-extras.sh` PASS
