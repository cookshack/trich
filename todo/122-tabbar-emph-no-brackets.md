# 122 — Tab bar current tab uses emph color, other tabs regular text; remove `[ ]` brackets around current tab

Status: queued: ready — owner feedback 2026-12-24: current tab uses emph color, others regular text, drop `[ ]` brackets around current tab; 121/125/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 122 worker
Priority: p1
Area: host area tab bar typography/colors / bracket removal / tab geometry+hit
/ PPM+docs tests
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_render.c,host_internal.h if helper,
host_commands.c if tab click-close geometry helpers/hit handling,README.md,
tests/106-add-tab.sh,tests/073-m7-commands.sh if tab color/bracket assertions,
affected tab PPM tests,new focused tab-bar test}`; no logic-go/service/
protocol/launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** top/processes/options host_processes/commands/input/render/tests sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared host files require named function/hunk split or serialize; 122 owns visible tab-bar draw/colors/bracket removal/entry geometry/click-close sections in `host_render.c`/`host_internal.h`/`host_commands.c`/`host_input.c`/tests106/073/new focused test — named function/hunk split with 064/070 or serialize. **Split required (named sections):** **103/105** VC host commands/input/render hunks; **104** hint/footer render; **107** isearch render/input; **108** commands/input About hook; **109** host_input tests; **110** assist render/geometry; **117** pane chrome/tab-bar draw; **118** persistent render/lifecycle; **119** host_input/render scroll; **124** palette/theme/tab colors; **098** logic-only service production disjoint. Merged **121** hidden-bar/0-tab geometry, **125** display-buffer keys, **127** per-pane modelines, **120** top layout, **116** Dir header, **114/115** samples/symbol keymap baselines preserve geometry/hit/behavior. **Doc-only coordination:** host README tab-bar/palette docs, test numbering/PPM baselines and shared tab PPM/test hunks (`tests/106-add-tab.sh`, `tests/073-m7-commands.sh`); lead integrates docs. **Parallel-safe with:** **098** (logic-only), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **108** (host special_views/commands if named split), **119** if host_input/render split; otherwise named splits/avoid. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve one top tab bar for n_tabs >= 1, 0-tab hidden geometry, tab click-close/select/IDs, area/window tab ownership, dark/light palettes, scale/zoom, partial-redraw visual hashing/windowed parity, and no bracket remnants in visible cells. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
