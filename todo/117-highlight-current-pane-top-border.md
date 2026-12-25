# 117 — Highlight the current pane's top border like Trich

Status: done 2026-12-25 — reconciled: implementation already merged in main on 2026-12-24 (final commit `0b6bb4e`, ancestor of `485bef9`); card body/acceptance retained as history; lead queue sync no code change.
Priority: p1
Area: host pane chrome / active-pane focus highlight / dark+light renderer
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_render.c,host_internal.h if a
palette field/geometry helper is added,wayland-host.c if palette changes,
README.md,tests/073-m7-commands.sh,tests/075-m7-theme.sh,new focused PPM/
chrome test or existing pane/theme tests}`; no service/protocol/launcher/bench
production changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_internal.h option fields/host_commands.c/host_special_views.c/host_render.c command-picker count cap/tests163), **070** (`42a7704` host_render.c symbol-overlay draw helpers/functions (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`)/`host_special_views.c` pointer parity/tests164), **099/101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **104** hint/footer render hunks; live **105** VC log highlight if `host_render.c` touched; live **107** isearch status render if needed; live **108** host_internal palette/resolver hook; live **110** Assist partial geometry; live **118** persistent special-view render/lifecycle; live **119** scroll/redraw helper/internal; live **122** tab-bar visibility/colors/geometry; merged **124** palette/theme baseline; live **098** logic-only service production disjoint (docs only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** host README palette/chrome docs/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only), **103** (host_vc/commands/input; 117 avoids those unless named split), **107** if no `host_render` status hunk or named split, **108** if no internal palette hunk or named split, **113** (runner files disjoint; docs/timing coordination), **119** if host_render/internal split, **110** if partial render named split/avoided; otherwise named splits/avoid. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve dark/light/scale/theme palette, single/split pane geometry, per-pane modelines, partial redraw/hit-testing, and redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
