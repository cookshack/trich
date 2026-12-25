# 164 — Active-line underline and cursor use the same orange as the current-line gutter number

Status: done 2026-12-25 — merged `72b15eb` (rebased ce0c29c/bfb46ae/fab50d7 onto 72b15eb base 2e9696b): palette cursor/active_line = gutter_active_fg orange across all 4 palettes, active_line_dim 40% orange over bg (dim-blue gutter_active_dim_fg preserved), palette_data.h/UI JSON/check_palette.py/syntax README/syntax checks; host comments only in active-line/cursor draw; new focused 196 orange core+service PPM parity test, updated 075/155/167/177/test-editops/host_unit/docs. Worker gates: build PASS, `make -C syntax check` PASS, host-unit 1096/0, 196/177/075/155 twice PASS, 167 cursor probes PASS; lead post-rebase host_bridge_check PASS, host-unit 1109/0, 196 PASS, canonical rebuilt fresh, ops tiers 196 (209/159). Residual: prompt/goto cursors now orange via pal->cursor; 161/test-editops/167/078 baseline failures pending 157 no-tab and editops pre-existing phase1b.
Priority: p1
Area: shared palette UI colors / host editable active-line underline + cursor draw / theme tests+docs
Verified against: main `2c044c6` (2026-12-25; planner sync #83; 155 done `b857e45`, 161 done `193dc31`, 168 done `48aebf9`; in flight 157/162/164/165; ready 167 only; includes merged 156/113/107/129/154/160 bases)
Touches: `syntax/palette/{palette_data.h,palette_ui.json,check_palette.py}`, `syntax/{host_bridge_check.sh,acceptance_check.sh if metadata/check updates,README.md}`, `host-wayland/{host_render.c (service editable active-line underline + cursor fill only),host_input.c (core/local active-line/cursor draw only),host_internal.h (host_active_line_color/helper comments if needed),README.md}`, `host-wayland/{tests/075-m7-theme.sh,tests/155-color-themes.sh,tests/177-active-line-color.sh,test-editops.sh,new focused active-line/cursor color test,host_unit_tests.c}`; no logic-go service/PROTOCOL/option-schema/theme-engine/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `155c4f9`), **165** (in flight WIP `e39a5d8`), **167** (ready); `host_input.c` shared with **157**, **162** (in flight WIP `710949f`); merged **155** (`b857e45`) output editable and **161** (`193dc31`) modeline basename baselines preserve-only — **Split required:** 164 owns palette `cursor`/`active_line`/`active_line_dim` + `host_active_line_color` + service active-line underline/cursor fill block + core-local active-line/cursor draw + palette checks/PPMs; 157 owns tab removal/geometry; 162 owns global routing; 165 owns `host_draw_modeline_row`; 167 owns column overlay; coordinate named splits or serialize. Merged **168** (`48aebf9`) close-x, **128/124/129/113/156** baselines preserve-only. **Doc-only coordination:** README palette table/M7-T12 docs/test-numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (164 palette files disjoint from active 157/162/165/167 but shares host_render/host_input via named splits); merged **155/161/163/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback: when editing, the current line's underline and the cursor block should be the same orange the current line's gutter number uses, so the cursor, active line, and active gutter number read as one accent. Currently the active gutter number is the warm accent (`gutter_active_fg`) while the underline/cursor are blue (`cursor`/`active_line`).

## Current state

- Shared palette (`syntax/palette/palette_data.h`; mirrored `palette_ui.json`; checked by `check_palette.py`): `cursor` and `active_line` are both `#268bd2` (Solarized dark/light), `#58a6ff` (modern dark), `#0969da` (modern light); `active_line_dim` is 40% cursor over background. `gutter_active_fg` is already the warm/orange accent: `#dc322f` (Solarized dark/light), `#ffa657` (modern dark), `#bc4c00` (modern light); `gutter_active_dim_fg` is blue (`#268bd2`/`#58a6ff`/`#0969da`).
- Host renderer draws active-line underline with `host_active_line_color(pal, focused)` -> focused `pal->cursor`, unfocused `pal->active_line_dim` (`host_internal.h:920-923`, `host_render.c:11900-11902` service panes, `host_input.c:2477` core/local) and cursor fill with `pal->cursor` (`host_render.c:11942`, `host_input.c:2486`, prompt cursor 12272/12494). Current-line gutter number uses `pal->gutter_active_fg` when focused (`host_render.c:11788-11790`, `host_input.c:2192-2193`, etc.).
- 128 made `active_line == cursor` (blue); owner now wants both to match the gutter active number's orange token.

## Requirements

- Focused editable panes: active-line underline and cursor use the same orange color as the focused current-line gutter number (`gutter_active_fg`) in all four palettes (Solarized dark/light, modern dark/light). Update `cursor` and `active_line` to equal `gutter_active_fg` in `palette_data.h`/`palette_ui.json` (keep `active_line == cursor`), recompute `active_line_dim` as the documented 40% cursor hue over background, and keep `gutter_active_dim_fg`/unfocused semantics coherent (unfocused underline dim of the orange; inactive gutter number may remain dim blue unless palette consistency requires update — document choice).
- Enforce relation in `check_palette.py`: `active_line == cursor == gutter_active_fg`, `active_line_dim` 40% blend, contrast thresholds still pass (adjust only if the orange values legitimately fail a threshold; never weaken security/accessibility checks silently — record measured contrasts), JSON/C sync check passes.
- Update host tests/PPM probes that assert blue cursor/active-line colors across themes/editops/service/core/split focus, plus README palette table/M7-T12/comments; ensure prompt cursor behavior is documented (owner asked editable cursor; if prompt cursor keeps `pal->cursor` it will also become orange — verify acceptable PPMs/tests and mention).
- Preserve all other palette fields/geometry/selection/theme switching and 128/129 behavior; no new palette fields unless genuinely required for unfocused active-line dim.

## Acceptance

- `python3 syntax/palette/check_palette.py`/`syntax/host_bridge_check.sh` PASS; focused `tests/075-m7-theme.sh`, `tests/155-color-themes.sh`, `tests/177-active-line-color.sh`, `test-editops.sh`, new focused active-line/cursor color test PASS twice; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); host-unit tests PASS.
- Evidence: PPM/pixel/log samples for all four palettes showing cursor + underline == gutter active number color, focused/unfocused/split/core/service/editops, contrast numbers and docs update; report branch, commits, exact commands/results, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-164"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-164-cursor-orange "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render/host_input splits against active **155/157** and sibling cards **161/162/165/167/168** (merged 107 baseline preserve-only).
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
