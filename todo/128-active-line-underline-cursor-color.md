# 128 — Active-line underline uses the cursor color (Bred parity)

Status: done 2026-12-25 — merged `9a69e41` (rebased `fe8e1e9`+`28b3e47`+`9a69e41` onto main 59b0216): palette active_line=cursor all four palettes (Solarized dark/light `#268bd2`, modern dark `#58a6ff`, modern light `#0969da`), active_line_dim 40% cursor-over-background (`#0f5174`/`#a7cbdc`/`#2b4d74`/`#9dc3f0`); `host_active_line_color` helper drives host_render service + host_input core/local underline; palette_data.h/palette_ui.json/check_palette.py checks + syntax README + host README M7-T12/table; host_unit palette/helper tests + `tests/177-active-line-color.sh` 466 lines (all palettes core/service split PPMs, focus swap, live theme, partial/full byte parity, non-leak) + test-editops mask fix. Gates: worker focused 075/155/177/test-editops twice PASS + host-unit 539/0 + syntax checks PASS + full host pass old base 3m18s; lead post-rebase focused 177/075/155 PASS + host-unit 675/0 + editops PASS; combined full host gate on merged main. Residual: no new palette fields/theme engine; legacy underline colors intentionally changed.
Priority: p1
Area: host renderer / editable active-line underline / cursor color / shared palette metadata
Verified against: main `fab8455` (2026-12-25; includes 124 palette/theme work `9b339c1`/`6f90141`, 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, 112/106/127/120/121/125/116/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `syntax/palette/palette_data.h`, `syntax/palette/palette_ui.json`,
`syntax/palette/check_palette.py` only if adding a focused-underline/cursor relation check,
`syntax/{host_bridge_check.sh,acceptance_check.sh}` (verify), `syntax/engine/*` only if
printed/check metadata needs adjustment, `syntax/README.md`;
`host-wayland/{host_render.c,host_input.c,host_internal.h if a helper is needed,README.md}`;
`host-wayland/test-editops.sh`, `host-wayland/tests/075-m7-theme.sh`,
`host-wayland/tests/155-color-themes.sh`, optional new focused active-line/cursor test.
No logic-go service/PROTOCOL/option-schema changes, no new theme-file engine, no launcher/bench
changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize).
(`9b339c1` shared palette registry + modern palette/theme switching core, `6f90141`
focused palette test/docs/schema docs), **064** (`1ae4c41` top/options/option schema),
**070** (`42a7704` symbol overlays/service/bench/docs), **106/111/116/120/121/125/127**
are preserve-only baselines. **Split required (named sections):** live **129** (modeline
parity: editable dir on right, per-pane close x, remove mode-name text) shares
`host_render.c`/`host_input.c`/`host_internal.h`/README/PPM tests but owns different
functions: 128 owns `pal->active_line`/`pal->active_line_dim`/`pal->cursor` palette
values + active-line underline / cursor fill drawing in `host_render.c` and the
core-local active-line/cursor draw in `host_input.c` + active-line/cursor PPM
probes/tests; 129 owns `host_pane_modeline_geom`/`host_core_modeline_geom`/
`host_draw_modeline_row`/`host_modeline_label`/`host_log_modeline*`/
`host_modeline_pane_at`/modeline pointer handling + modeline tests161/095/137/
test-headless. Do not edit 129's modeline functions/hunks (or coordinate exact
function ownership); shared palette tests `075-m7-theme.sh`/`155-color-themes.sh`
hunks split by 128's active-line/cursor assertions vs 129's modeline assertions
(doc/test-hunk coordination; lead integrates shared hunk). Other live host cards
**104/105/107/108/109/110/113/117/119/122** share host_render/input/special_views/
commands/README/tests in other sections — named function/hunk splits or serialize;
**098** is logic-only service production disjoint; **113** edits runner files
(Makefile/test-headless.sh/tests/run.sh/logic test.sh) while 128 edits existing
test scripts/PPM probes (docs/test-numbering coordination only). **Doc-only
coordination:** README palette table/M7-T12 docs, TEST-COVERAGE/test numbering/
PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098**
(logic service production files), **113** (runner production files disjoint;
docs/test numbering only), **108** (host_special_views/commands/internal;
production disjoint from palette/active-line draw), **129** only with the named
`host_render.c`/`host_input.c` function/test-hunk split above (or serialize);
other cards avoiding 128's palette/active-line/cursor files/hunks. Preserve C
host + Go logic service split, canonical contracts, 075 path-attempt policy,
role checks, security/redaction, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
edits.

## Goal

Owner feedback (2026-12-25): in Electron Bred the active-line underline uses
the same color as the cursor; Trich's active-line underline is too light /
uses a different token. Make Trich's editable active-line underline read as
the cursor accent color rather than a washed-out warm/grey highlight.

## Current state

- Electron Bred (`~/src/bred`, external oracle): `css/bred.css`
  `.frame.current > .paneWW.current { --clr-active-line: var(--clr-point-current);
  --opacity-active-line: 1; }`, `.bred-point-line` and
  `div.cm-line.cm-activeLine::after` use
  `box-shadow: inset 0 -1px 0 0 var(--clr-active-line)` at
  `opacity: var(--opacity-active-line)`, while the editable cursor
  `.cm-layer > div.cm-cursor { border-left: var(--width-point) solid
  var(--clr-point-current); }` and current-pane `.bred-point { background:
  var(--clr-point-current); }` use the same `point-current` color;
  `js/theme-solarized.js` sets `common.pointCurrent = common.nb3`. Default
  non-current panes use the same `point-current` at 0.3 opacity.
- Trich shared palette (`syntax/palette/palette_data.h`, mirrored by
  `palette_ui.json` and documented in `host-wayland/README.md` M7-T12):
  Solarized dark `cursor` `#268bd2`, `active_line` `#6e2f33`,
  `active_line_dim` `#212c35`; Solarized light `cursor` `#268bd2`,
  `active_line` `#ed9489`, `active_line_dim` `#f8d9c8`; modern dark `cursor`
  `#58a6ff`, `active_line` `#21262d`, `active_line_dim` `#12171e`; modern
  light `cursor` `#0969da`, `active_line` `#eaeef2`, `active_line_dim`
  `#f6f8fa`. Active-line underline is a different hue/token from cursor and
  light/modern values are very pale/near-background.
- Host renderer: service editable panes draw the point-line underline in
  `host_render.c` as `buf_fill_color(b, ux0, uy, x1 - s, uy + s,
  focused ? pal->active_line : pal->active_line_dim)` and draw the cursor
  cell with `pal->cursor` (in the same point-line render path); core-local
  editable panes in `host_input.c` draw the underline with
  `pal->active_line` and the cursor with `pal->cursor`. `host-wayland/README.md`
  currently calls the underline "red-tinted, dimmer in inactive panes" and
  its M7-T12 palette table lists the old `active_line`/`active_line_dim`
  values.
- Existing PPM probes couple cursor color and blue pixels:
  `host-wayland/test-editops.sh` scans for `#268bd2` blue pixels to locate
  the cursor bar while masking inactive gutter blue; if the focused
  underline becomes the same blue as the cursor across the line, that probe
  must mask/exclude the underline row too (or use geometry/different marker).
  `tests/075-m7-theme.sh` asserts light core has blue cursor-accent pixels;
  `tests/155-color-themes.sh` runs modern dark/light surface PPM probes.
  `syntax/engine/{host_bridge_test.c,acceptance_test.c}` dump `cursor`,
  `active_line`, `active_line_dim` and `palette/check_palette.py` verifies
  JSON<->C parity/contrast.

## Requirements

- Adopt Bred's relationship in all four built-in palettes (Solarized dark,
  Solarized light, modern dark, modern light): the **focused editable pane's
  active-line underline must use the exact same RGB as the cursor color**
  (`pal->cursor`). Do not change the cursor palette values themselves
  (Solarized `#268bd2`, modern dark `#58a6ff`, modern light `#0969da`);
  adopt the "underline = cursor color" semantics, not Bred's red literal.
  Set the shared registry `active_line` values equal to `cursor` (and keep
  `palette_ui.json`, `palette_data.h`, docs/table in sync), or use a single
  shared helper that makes focused underline == cursor while keeping
  metadata/table truthful; all four palettes must satisfy
  `active_line == cursor`.
- Inactive/non-focused editable panes keep a dimmed highlight, but it must
  be the cursor hue dimmed toward the background (analogous to Bred's 0.3
  opacity `point-current` on non-current panes), not a separate warm red/grey
  token. Derive/update `active_line_dim` consistently in both C and JSON (and
  document the derivation/table values); preserve readable contrast between
  focused underline, inactive underline, background and selection. Keep
  gutter active-number colors (`gutter_active_fg` etc.), selection/diff/theme
  UI colors unchanged; do not conflate the underline with gutter or pane
  border colors.
- Apply consistently in both editable draw paths: service editable panes
  (`host_render.c` focused/inactive underline and cursor cell) and
  core-local editable panes (`host_input.c` underline/cursor). Preserve
  underline geometry (one cell-high bottom underline under the point line,
  gutter/text x clipping, scroll/selection/partial-redraw/hash, per-pane
  modeline geometry, hidden-tab/scale behavior), cursor geometry/size, and
  no mutation of buffer/service/protocol state.
- Update palette/check evidence: `syntax/palette/palette_data.h` and
  `palette_ui.json` stay in parity; add/adjust a palette check asserting
  focused `active_line == cursor` (and dim relation/contrast if applicable)
  and `check_palette.py` still passes contrast/duplicate-color checks;
  `syntax/host_bridge_check.sh`, `syntax/acceptance_check.sh`, and syntax
  `make check` PASS. Update `syntax/README.md` and `host-wayland/README.md`
  palette table/M7-T12 prose (active-line is cursor-colored, inactive dim
  cursor; remove "red-tinted" wording and old "unchanged default
  dark/light" claims only where the underline intentionally changes).
- Update PPM/host tests for the intended color change and keep cursor probes
  meaningful: focused underline pixels equal cursor palette color, inactive
  underline pixels equal dim cursor palette color, dark/light and
  modern-dark/modern-light covered; update `test-editops.sh` cursor PPM
  probes to exclude/mask the active-line underline row so cursor bar
  geometry still fails on a missing/wrong cursor; update
  `tests/075-m7-theme.sh` and `tests/155-color-themes.sh` color assertions as
  needed; add focused assertions/PPM probes for focused underline == cursor
  and inactive dim cursor across the four palettes (both core-local and
  service editable where practical). Logs/PPM must not leak tokens/secrets.
- Non-negotiables: preserve C host + Go service split, canonical contracts,
  075 path-attempt policy, role checks, redaction/non-leak, existing 124
  palette/theme switching/options baseline, 127 per-pane modeline geometry;
  no new theme-file engine or palette fields unless additive and justified;
  do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Acceptance

- `syntax/host_bridge_check.sh` and `syntax/acceptance_check.sh` (including
  `palette/check_palette.py` JSON/C parity + contrast) PASS; report exact
  commands and results. `make -C syntax check` if runnable.
- Focused host theme tests (`075-m7-theme.sh`, `155-color-themes.sh`,
  `test-editops.sh` cursor PPM probes, new focused test) PASS twice; report
  exact commands/times. Full `make -C host-wayland check` (or supported
  `HOST_TEST_JOBS`) PASS once, reporting any unrelated flake rerun.
- Before/after palette evidence for all four palettes: table showing cursor,
  active_line, active_line_dim hex values and PPM probe counts proving
  focused underline == cursor color and inactive underline == dim cursor
  color; document intentional default dark/light underline color change in
  README/test baseline docs; confirm gutter/selection/other palette colors
  unchanged except stated active-line values/dim derivation.
- Report branch, commit hash(es), exact commands/results, palette hex tables,
  PPM counts/probes, docs updates, residual limitations. Do not edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-128"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-128-active-line-cursor "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. If 129 is active in parallel, respect its
  named ownership: do not edit modeline geometry/draw/log/pointer functions
  or tests161/095/137/test-headless; coordinate shared test/doc hunks.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, palette tables, PPM evidence, residual risks.
