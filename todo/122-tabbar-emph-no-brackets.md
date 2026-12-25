# 122 — Tab bar current tab uses emph color, other tabs regular text; remove `[ ]` brackets around current tab

Status: queued: ready — owner feedback 2026-12-24: current tab uses emph color, others regular text, drop `[ ]` brackets around current tab; 121/125/127/064/070 merged baselines; no active workers; no active 122 worker
Priority: p1
Area: host area tab bar typography/colors / bracket removal / tab geometry+hit
/ PPM+docs tests
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_render.c,host_internal.h if helper,
host_commands.c if tab click-close geometry helpers/hit handling,README.md,
tests/106-add-tab.sh,tests/073-m7-commands.sh if tab color/bracket assertions,
affected tab PPM tests,new focused tab-bar test}`; no logic-go/service/
protocol/launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_render.c command-picker count cap/host_commands.c/host_internal.h/host_special_views.c/tests163), **070** (`42a7704` host_render.c symbol-overlay draw helpers/functions/host_special_views pointer parity/tests164), **121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC host commands/input/render hunks; live **104** hint/footer render; live **107** isearch render/input; live **108** commands/input About hook; live **109** host_input tests; live **110** Assist render/geometry; live **117** pane chrome/tab-bar draw; live **118** persistent render/lifecycle; live **119** host_input/render scroll; merged **124** palette/theme baseline; live **098** logic-only service production disjoint.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** host README tab-bar/palette docs, test numbering/PPM baselines and shared tab PPM/test hunks (`tests/106-add-tab.sh`, `tests/073-m7-commands.sh`); lead integrates docs. **Parallel-safe with:** **098** (logic-only), **113** (runner files disjoint; docs/timing coordination), **107** (host_input named split isearch vs tab keys; core/editkeys disjoint), **108** (host special_views/commands if named split), **119** if host_input/render split; otherwise named splits/avoid. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve one top tab bar for n_tabs >= 1, 0-tab hidden geometry, tab click-close/select/IDs, area/window tab ownership, dark/light palettes, scale/zoom, partial-redraw visual hashing/windowed parity, and no bracket remnants in visible cells. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Match Trich tab-bar emphasis and clean labels: render the current tab in the
palette emphasis color (`text_emph`) and all other tabs in regular tab text
color (`tab_text`/documented regular text), and stop drawing `[`/`]` brackets
around the current tab title, with tab bar geometry/hit-testing/PPM/docs/tests
updated accordingly.

## Current state (verified on main `9dc2d7da6`)

- `host-wayland/host_render.c` `draw_area_tab_bar()`:
  - `HostColor tab_fg = pal->text_emph;` applies to every tab's bracket,
    title/Dir icon/name and close char; so current and other tabs look the
    same brightness.
  - For active tab, `lead[0] = '['` and `close = "] "` render brackets around
    the title (e.g. `[title]`); inactive tabs render spaces in those slots.
  - `slot` save icon uses `pal->text_emph`; `host_tab_entry_cells()` returns
    `cells + (active ? 3 : 2)` to account for brackets/padding.
- Palette fields already exist: `text_emph` (focused tab/overlay) and
  `tab_text` (unfocused; README palette table lists it) in dark/light themes.
- Electron `css/bred.css`: `.tabbar-tab { color: var(--clr-text) }` and
  `.tabbar-tab.current { color: var(--clr-emph); background: var(--clr-bg) }`;
  tab labels have no `[ ]` bracket characters.
- `tests/106-add-tab.sh`, `tests/073-m7-commands.sh` and tab PPM/hit tests
  contain tab geometry/bracket/color expectations and close-click offsets that
  must be updated intentionally.

## Requirements

- In `draw_area_tab_bar()`, select per-tab text color by active state: current
  tab (`t == active_index`) uses `pal->text_emph` for its title/name/Dir icon/
  label/close glyph, while non-current tabs use regular tab text
  (`pal->tab_text` as documented "unfocused" palette color, or equivalent
  documented regular text color matching Trich `--clr-text`; keep save icon
  current emphasis as before). Ensure dark and light themes visibly distinguish
  active vs inactive text (PPM color probes), Dir folder icon/label still uses
  active/inactive color correctly, and modified save icon/status chrome is
  unaffected.
- Remove the `[` and `]` characters around the current tab title (no bracket
  text on any tab). Keep clean spacing/alignment for active and inactive tab
  entries; update `host_tab_entry_cells()`, `host_area_tab_at()`/
  `host_area_tab_start_cells()`/tab strip/close geometry and any pointer
  hit-testing/commands/tests that assumed `[`/`]` cells or offsets. Preserve
  tab selection clicks and active-tab close behavior: if the trailing `]`
  previously doubled as the active close hit target, retain an equivalent
  documented close target region/hit behavior (or move it to the tab's close
  area like Trich's tab x/close control) without requiring a visible bracket
  glyph; tests/README must state the close hit geometry clearly. Do not change
  tab visibility rules (n_tabs >= 1 bar visible; 0 tabs hidden per card 121 —
  coordinate the split if both cards are active).
- Keep tab titles/widths capped/truncated as before within max width, Dir icon
  replacement and `Dir ` prefix stripping, active index/tab_id/partial-redraw
  hashes, windowed/legacy parity, zoom/scale, and click logs working. Update
  `host-wayland/README.md` tab-bar/palette docs (active emph, inactive regular
  text, no brackets, close hit geometry) and affected tests/PPM baselines; add
  focused PPM/geometry assertions for active vs inactive text color and absence
  of bracket glyphs.

## Acceptance

- Current tab title/icon is emphasis-colored, every other tab is regular
  tab-text color in dark and light themes; no `[`/`]` brackets appear in the
  tab bar; tab entry spacing/widths and active/inactive selection/close click
  hit geometry (documented) work; tab PPM ink/color checks and existing tab
  add/select/close/cycle/restore/command tests pass after intentional updates.
- Focused tab-bar/tests106/073 scripts pass twice; full
  `make -C host-wayland check` passes; report branch, commit,
  exact tests/log/PPM evidence (active vs inactive colors and no-bracket ink),
  close-hit geometry, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-122"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-122-tabbar-emph "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
