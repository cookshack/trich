# 172 — Close x icons use regular text color (not red error color), like Bred

Status: done 2026-12-25 — merged `49c7234` (rebased 1198c88 onto 44494c3): window close uses `text_dim` matching other controls; modeline/Dir header close use focused `text_emph`/unfocused `text_primary`; no close icon uses SYN_ERROR red; shared 168 glyph geometry/stroke/scale/clipping/hit/visibility preserved, Dir clear tick and other error red uses unchanged; updated 195 (all palettes/focus/hover/scale2/window/modeline/Dir red-absence), 161/197, host_unit 1262/0, README/TEST-COVERAGE. Worker focused 195/161/127/129/177/196/197/075 PASS twice (serial reruns documented), full host attempt hit unrelated 184 timeout flake then 184 serial PASS; lead post-rebase host-unit 1262/0 + focused 195/161/197 PASS, canonical rebuilt fresh, tiers unchanged. Residual: full host parallel flake 075/129/184 passed serial; no new test number (195 extended).
Priority: p1
Area: host close-x glyph color / window control + modeline + Dir header close icons / palette semantics / tests+docs
Verified against: main `6149ae7` (2026-12-25; planner sync #90; no active workers; includes merged 168 shared close-x glyph `48aebf9` and 129/161 modeline baselines)
Touches: `host-wayland/{host_render.c (close-x icon color at host_draw_modeline_row modeline close ~3724 and host_draw_dir_header close ~10272 + optional color helper only),host_platform.c (draw_window_controls window close i==3 color ~254 only),host_internal.h (helper decl/comment if added),README.md,TEST-COVERAGE.md,tests/195-close-x-icon-match.sh,tests/161-per-pane-modelines.sh if close-color assertions,new focused/close color PPM checks,host_unit_tests.c}`; no logic-go service/PROTOCOL/palette-data changes unless documenting existing color tokens; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active (no workers in flight); merged **168** (`48aebf9`) shared `host_draw_close_x_glyph()` geometry and **129** close-slot/modeline baseline are the direct base to change. **Split required:** if launched alongside **169** (column zero-based), **170** (modeline dir clickable), or **171** (initial window presentation), 172 owns close-x color tokens/callers only (modeline close draw, Dir header close draw, window close control color, optional `host_close_x_color` helper + close-color assertions); 169 owns column indicator; 170 owns modeline dir segment geometry/click; 171 owns startup present flow in host_platform (named split vs draw_window_controls); coordinate named function/test-hunk ownership or serialize. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **170** if shared host_render callers stay in distinct functions/hunks (named split); **169** named host_render split; **171** only if host_platform changes are distinct functions (named split); strictly disjoint with none among 169-171 if sharing host_render/host_platform; merged 155/156/157/161-168 baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129/161 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback: close x icons should use the regular text/icon color like Bred; red is reserved for errors/things needing attention. Native host currently draws all close x icons in the error red token (`SYN_ERROR`), making normal window/pane close controls read as errors.

## Current state

- Shared close-x geometry added by 168 (`host_draw_close_x_glyph`, `host_render.c:3568+`) is used by window titlebar close, per-pane modeline close, and Dir header close, but every caller passes error red:
  - `host_render.c` per-pane modeline close (~3724): `host_draw_modeline_close_icon(..., pal->syntax[SYN_ERROR], ...)`
  - `host_render.c` Dir header close (~10272): `host_draw_modeline_close_icon(..., pal->syntax[SYN_ERROR], ...)`
  - `host_platform.c` `draw_window_controls` (~254): `HostColor fg = i == WINDOW_CTRL_COUNT - 1 ? pal->syntax[SYN_ERROR] : pal->text_dim;` (other window controls use `text_dim`).
- Bred oracle: close icons are regular-colored: `~/src/bred/js/pane.mjs:415-417` renders `.bred-close > img('img/x.svg', ..., 'filter-clr-text')`, `css/bred.css:1913-1929` `.bred-close > img { width:70% }`, `.filter-clr-text { filter: var(--filter-clr-text) }` (`--filter-clr-text: var(--filter-clr-solarized-base00)` = regular `--clr-text`), shown on `.paneWW.current`/`:hover`; red `--clr-nb3` is used for errors/warnings (`mini-search-fail`, diagnostics, broken links), not close controls. Native has no separate close color helper; 195-close-x-icon-match.sh asserts shared glyph geometry/color currently red.
- Note `SYN_ERROR` remains correct for actual error/attention semantics (error syntax, broken links, error markers/status), only close controls should stop using it.

## Requirements

- Use regular text/icon coloring for all close x icons: window titlebar close control matches other window controls' regular color (e.g. `pal->text_dim`, or documented hover/focus treatment), and per-pane modeline/Dir header close uses Bred-like regular text color (`pal->text_primary` unfocused / `pal->text_emph` focused or consistent `text_dim`/`text_primary` mapping across palettes; document chosen token mapping with Bred `filter-clr-text` equivalence and hover/focus/visibility rules). No close icon may use `pal->syntax[SYN_ERROR]`/red error tokens.
- Keep red reserved for error/attention semantics elsewhere (error syntax spans, broken links, error/diagnostic markers/status banners); do not alter unrelated error uses or palette values unless a small documented helper token addition is clearly needed (prefer existing tokens; no palette schema churn).
- Preserve shared close-x geometry/size/stroke/scale/clipping/centering/hit targets/actions from 168, focused/hover visibility, Dir header clear-marks icon color unchanged, PPM/redraw/hash parity; update 195/161/README/TEST-COVERAGE unit/PPM assertions from red to regular color and add checks that red is not present on close pixels across all palettes/focus/scale2/window+modeline+Dir.

## Acceptance

- Focused `tests/195-close-x-icon-match.sh` updated + new/extended close-color assertions PASS twice; `tests/161-per-pane-modelines.sh`, affected PPM/theme tests and host-unit PASS; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); PPM pixel/log evidence for window/modeline/Dir close regular color all palettes/focus/scale2/narrow/split and red-absence, hit actions still work; report branch, commits, exact commands/results, docs/residuals.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-172"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-172-close-x-color "$WT" main`
  (reuse/reset if exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render/host_platform splits vs 169/170/171 if launched together; coordinate with lead.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, PPM/log evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #90 (merged to main).
