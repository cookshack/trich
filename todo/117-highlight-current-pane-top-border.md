# 117 — Highlight the current pane's top border like Trich

Status: queued: ready — owner feedback 2026-12-24: "highlight top border of
current pane like trich does".
Priority: p1
Area: host pane chrome / active-pane focus highlight / dark+light renderer
Verified against: main `0633e2dc4` (2026-12-24; Electron `css/bred.css`
`.frame.current > .paneWW.current` uses
`box-shadow: inset 0 0.2rem var(--clr-nb0), inset -1px -1px var(--clr-text-light)`
— a top nb0 bar on the current pane; `--clr-nb0` is Solarized blue. Native
`host_render.c` only draws a left focus border (`pane_focus_border`) on the
focused pane and divider borders when split; there is no top highlight bar on
the current pane, including single-pane layouts)
Touches: `host-wayland/{host_render.c,host_internal.h if a
palette field/geometry helper is added,wayland-host.c if palette changes,
README.md,tests/073-m7-commands.sh,tests/075-m7-theme.sh,new focused PPM/
chrome test or existing pane/theme tests}`; no service/protocol/launcher/bench
production changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with merged **099** (`14e3bfa26`)
(top sort/process host commands/input/processes/tests131-132 vs 117
host_render/internal/trich-host pane chrome; README doc-only) or active
**111** (logic restore/service/socket; 117 host-only; README/test numbering
doc-only). Active **101** owns Man heading draw/palette in `host_render.c`/
`host_internal.h` — 117 owns pane focus top-bar chrome in `host_render.c`/
`host_internal.h` (and trich-host palette if added): **split required**
named host_render/internal sections (101 Man palette/draw; 117 pane focus
chrome/geometry) or serialize; tests135/088 disjoint from tests073/075.
Queued **104/105/107/110/116/118/119** touch `host_render.c`/`host_internal.h`/
`wayland-host.c` in different sections (hint removal, VC log highlight,
isearch status, Assist partial geometry, Dir header/row draw, persistent
special views, touchpad scroll) — assign named function/hunk splits or
serialize; **098** is logic-only (disjoint production), **103** host_vc/keys
(host_render disjoint unless 103 adds render hunk — coordinate), **108** host
special/commands (disjoint production except internal palette if added —
split), **109** pointer/clipboard host_input/trich-host (split trich-host
if palette/debug overlap), **114** samples/tests096/142 disjoint production
from 117 tests073/075/README docs => parallel-safe, **115** host commands/
input/tests symbol keymap disjoint production from host_render/internal =>
parallel-safe. **Doc-only coordination:** host README palette/chrome docs,
test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:**
merged **099** (`14e3bfa26`), active **111**, queued **098** (logic-only), **103** (unless
render hunk added), **108** (unless palette internal hunk overlaps), **114**,
**115**. Preserve pane divider/split geometry, focused left border, tab/status/
focus behavior, overlay clipping, dirty-row hashing and zoom/scale. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Match Electron Bred's active-pane emphasis by drawing a clear top border/bar
across the current (focused) pane in the Trich blue/nb0-equivalent palette
color, in both single-pane and split layouts, so the current pane is obvious
at the top edge just like Trich.

## Current state (verified on main `0633e2dc4`)

- Electron Bred `css/bred.css`:
  - `.paneWW` has inset `-1px -1px var(--clr-text-light)` shadow;
  - `.frame.current > .paneWW.current` replaces it with
    `box-shadow: inset 0 0.2rem var(--clr-nb0), inset -1px -1px var(--clr-text-light)`
    ("as in .paneWW, plus nb0 bar on top");
  - `--clr-nb0: var(--solarized-blue)` in Solarized themes.
  - The area tab bar is a sibling outside `.paneWW`, so the top bar belongs to
    the pane rectangle below the area tab bar.
- Native `host_render.c` per-pane loop: computes pane rect `x0,y0,x1,y1`
  (`y0 = content_top + p->y*line_h`, panes under the area tab bar), sets
  `focused = p->id == v->active_pane`. When `v->n_panes > 1` it fills
  `pane_divider` on the left and top cell edges; when focused it fills the
  left edge (`x0..x0+s` from y0 to y1) with `pane_focus_border`. A second
  focused-pane pass after dividers redraws only the left focus border above
  dividers. There is no top focus bar on the focused pane (single pane has
  only the left edge; split panes get a divider top edge shared across all
  panes rather than a focused highlight).
- Palette (`host_render.c` `host_palettes[2]` / `host-wayland/README.md`):
  `pane_focus_border` is dark `#c09070`, light `#268bd2` blue; `pane_divider`
  dark `#443a3a`, light `#93a1a1`. Electron's nb0 bar is Solarized blue
  (`#268bd2`) in the Solarized theme; decide/document whether the top bar
  reuses `pane_focus_border` or adds a dedicated palette field matching Trich
  nb0 so dark/light stay intentional and theme-tested.
- Existing PPM/chrome assertions live in `tests/073-m7-commands.sh` (split
  pane/overlay clipping, focus border blue pixel at `gR.x-1`, `gL.x-1`),
  `tests/075-m7-theme.sh` (light split focused pane blue border), and
  toolbar/pane tests; adding a top bar changes pixel counts/geometry and must
  update/add intentional probes rather than weaken assertions.

## Requirements

- Draw a visible top focus highlight/bar across the focused pane's top edge
  (`x0..x1`, height ≈ Trich `0.2rem` scaled to host pixels with `scale`,
  minimum 1px, kept inside the pane rect and not overlapping the area tab bar,
  status bar, or neighboring pane). It must appear in single-pane layouts as
  well as split panes, for every focused pane type (editable/Code/Dir/VC/
  output/Man/About/Options/Buffers/Describe/Messages/prompt overlays), and
  move to the newly focused pane on pane next/switch, splits, zoom, tab/area
  switches, and script focus changes. Preserve the existing focused left
  border (`pane_focus_border`), divider behavior for non-focused boundaries,
  and overlay clipping/rendering (overlay content must not erase the focused
  pane's top highlight; where an overlay fills the pane, keep/document the
  focus chrome per Trich/existing tests).
- Use the active palette/theme for the highlight so light and dark are
  explicit and Trich-consistent (Trich nb0 blue for the top bar; if reusing
  `pane_focus_border`, verify dark/light values against Trich and document;
  add a palette field/README table row if a dedicated top focus color is
  cleaner). Keep host render/dirty-row visual hashing/damage consistent so
  focus changes redraw the affected top rows without stale pixels.
- Update `host-wayland/README.md` palette/chrome docs and affected tests:
  add/extend PPM assertions that the focused pane has a blue/nb0 top bar
  spanning its top edge in single-pane and split layouts, the unfocused pane
  does not get the same top bar (or only has the shared divider), and dark and
  light themes render the intended color; update existing 073/075 focus-border
  pixel probes to account for the new bar without weakening overlay/split
  coverage.

## Acceptance

- Focused pane shows a clear top border/highlight matching Trich in both dark
  and light themes; single-pane and split focus changes move the highlight to
  the correct pane; unfocused panes do not show it; existing pane dividers,
  left focus border, tab/status chrome, overlays/prompts, and zoom/layout
  behavior stay intact.
- `tests/073-m7-commands.sh`, `tests/075-m7-theme.sh`, and any new/updated
  focused pane chrome test pass twice; full
  `make -C host-wayland check` passes; report branch, commit,
  exact PPM/log evidence, palette choice, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-117"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-117-pane-top-highlight "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
