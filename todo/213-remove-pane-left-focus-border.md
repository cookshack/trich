# 213 — Remove focused pane blue left outline (keep top bar, dividers between panes)

Status: implemented 2026-12-29 on branch `agent/trich-remove-pane-left-border`
Priority: p1
Area: host pane chrome / focused-pane emphasis
Verified against: main `13feb3e` (2026-12-29)
Touches: `host-wayland/{host_render.c,README.md,TEST-COVERAGE.md,tests/073-m7-commands.sh,tests/214-pane-divider-always.sh}`.

## Problem

Owner feedback: the focused pane's blue left border plus top bar and modeline
is too busy. Bred separates panes with neutral interior lines; the extra blue
left outline is not wanted.

## Change

- `host_render.c` `draw_focused_pane_focus_chrome()` no longer fills the
  focused pane's left edge with `pane_focus_border`; focused emphasis is only
  the blue `pane_focus_top` bar, and the neutral `pane_divider` lines still
  draw only on interior boundaries between panes.
- Palette field `pane_focus_border` remains in the shared palette schema/data
  (no longer drawn by host pane chrome).
- Updated `214-pane-divider-always.sh` to assert the focused top bar and the
  absence of a blue left outline; updated `073-m7-commands.sh` overlay probes
  to assert no blue left border; docs/TEST-COVERAGE updated.

## Verification

- `make -C host-wayland trich-host` PASS
- `make -C host-wayland build/host-unit-tests` + run: checks=4036 failures=0
- `tests/214-pane-divider-always.sh` PASS
- `tests/075-m7-theme.sh` PASS
- `tests/197-modeline-fill.sh` PASS
- `tests/073-m7-commands.sh` still blocked by pre-existing stale expectations
  tracked in todo 042 (command-registry result and split overlay modeline
  geometry), unrelated to this change.
