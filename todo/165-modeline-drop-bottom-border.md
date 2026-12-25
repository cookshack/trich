# 165 — Remove modeline bottom border; use fill color like Bred

Status: done 2026-12-25 — merged `8c17e40` (rebased f03c6b9/e39a5d8 onto aa7bcb7): `host_draw_modeline_row` uniform `status_bg` fill with bottom status/focus border strip removed; focus text/icon emphasis, 161 basename/right dir, 168 close-x, 127/129 geometry/hit preserved; new focused `tests/197-modeline-fill.sh` 4-palette/scale2/service+core/split/Dir/output PPM evidence (status_border/pane_focus_border 0 pixels, 30 rows checked), host_unit `test_modeline_row_fill`, README/TEST-COVERAGE. Worker gates: build/unit 1109/0 twice, 197 PASS twice, 129/127/177/187 PASS twice, 191/195 PASS, 161 only known pending zero-tab section; full check stopped at pending 157 078 baseline. Lead post-rebase host-unit 1157/0, 197 PASS, canonical rebuilt fresh, ops tiers 197 (210/160). Residual: Dir header already no border; 161/078 pending 157.
Priority: p1
Area: host modeline row drawing / fill vs border / PPM+geometry tests
Verified against: main `2c044c6` (2026-12-25; planner sync #83; 155 done `b857e45`, 161 done `193dc31`, 168 done `48aebf9`; in flight 157/162/164/165; ready 167 only; includes merged 156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_render.c (host_draw_modeline_row and any Dir-header modeline border fill),host_internal.h if helper,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,tests/187-output-footer-modeline.sh,tests/129-modeline*.sh if present,new focused modeline-fill test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `155c4f9`), **164** (in flight WIP `bfb46ae`), **167** (ready) — **Split required:** 165 owns `host_draw_modeline_row` row fill/bottom-border drawing (Dir header top-line border only if same line); 157 owns tab removal/geometry; 164 owns palette/active-line/cursor; 167 owns column overlay; coordinate named function/test-hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline label, **168** (`48aebf9`) close-x, **162** (in flight WIP `710949f`; host_input/commands) is production-disjoint, **129/127/152/113/156/107** baselines preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (157 shares host_render/commands, 162 host_input/commands but 157 active; merged baselines preserve-only). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline geometry/hit contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner wants modelines to read like Bred's: a full fill row with no 1px bottom border line. Native host currently paints a bottom border line in the modeline row, adding visual noise and a line Bred does not have. Remove it and rely on the modeline fill (`status_bg` / Bred `--clr-fill`) plus existing text/icon color emphasis.

## Current state

- `host-wayland/host_render.c` `host_draw_modeline_row()` (~3706-3795): fills the row with `pal->status_bg`, then draws a bottom border strip when `g->row_y1 - s >= g->row_y0` using `focused ? pal->pane_focus_border : pal->status_border` (`buf_fill_color(b, g->pane_x0, g->row_y1 - s, g->pane_x1, g->row_y1, ...)` at 3722-3724). Text/icons then use `text_emph`/`text_primary`.
- Bred oracle: `~/src/bred/css/ed.css` `.edMl` / `css/bred.css` modeline/header rows use `background: var(--clr-fill)` (and `.mini-panel`/`#mini-panel` fill) with no bottom border line; current-pane emphasis is text emphasis (e.g. `.edMl-file` color) not a border strip. Core/no-service modelines use the same `host_draw_modeline_row`.
- Dir panes use the top path header as modeline-equivalent (129); verify whether its bottom border is the same unwanted line or a distinct header separator and document/treat consistently with the owner request (keep clickable path/close/clear geometry identical).

## Requirements

- Remove the bottom border strip from editable/output/Code/core modeline rows; row is filled uniformly with the theme fill (`pal->status_bg`) across focused/unfocused panes. Preserve focus indication through existing text/icon emphasis, pane focus borders elsewhere, save/close/mode icons and geometry (row height, modeline/content boundary, hit targets unchanged).
- Apply consistently to Dir top-line header modeline row where it draws the same bottom border; do not remove unrelated pane outer borders/dividers/top status bar borders.
- Update README modeline docs, comments about focused/unfocused border, and any PPM probes/assertions that match border color pixels on the bottom row; keep 129/161 geometry/log fields and 152 output busy/exit footer intact.
- Add focused PPM/unit test asserting the modeline row's bottom row uses fill color (no `status_border`/`pane_focus_border` strip) for focused/unfocused/split/core/service/output/Dir/all palettes/scale2, and that text/save/close/icons remain visible.

## Acceptance

- New focused test + `tests/161-per-pane-modelines.sh`, `tests/187-output-footer-modeline.sh`, affected 129/127/152 tests and host-unit tests PASS twice focused; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns).
- Evidence PPM/log samples showing fill bottom row across palettes/focus/split/core/service/Dir; report branch, commits, exact commands/results, docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-165"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-165-modeline-fill "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render function ownership against **155/157/161/164/167/168**; coordinate splits with lead.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
