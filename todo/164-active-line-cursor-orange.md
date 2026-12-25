# 164 — Active-line underline and cursor use the same orange as the current-line gutter number

Status: queued: ready (owner feedback 2026-12-25; planner sync #79) — owner: make current line underline and cursor both the same orange as the gutter num of the current line gets.
Priority: p1
Area: shared palette UI colors / host editable active-line underline + cursor draw / theme tests+docs
Verified against: main `1ff9bb6` (2026-12-25; planner sync #81; 156 done `419d7ff`, 113 done `bb5e1c0`; in flight 155/157; owner-feedback 161-168 ready; includes merged 107 `0221e7e`, 129/154/160 bases)
Touches: `syntax/palette/{palette_data.h,palette_ui.json,check_palette.py}`, `syntax/{host_bridge_check.sh,acceptance_check.sh if metadata/check updates,README.md}`, `host-wayland/{host_render.c (service editable active-line underline + cursor fill only),host_input.c (core/local active-line/cursor draw only),host_internal.h (host_active_line_color/helper comments if needed),README.md}`, `host-wayland/{tests/075-m7-theme.sh,tests/155-color-themes.sh,tests/177-active-line-color.sh,test-editops.sh,new focused active-line/cursor color test,host_unit_tests.c}`; no logic-go service/PROTOCOL/option-schema/theme-engine/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active output editable), **157** (in flight WIP `1577057`), **161** (modeline label), **165** (modeline border), **167** (column indicator), **168** (close-x); `host_input.c` shared with **162** (global routing), merged **107** isearch baseline, **155/157** — **Split required (named functions/hunks):** 164 owns palette `cursor`/`active_line`/`active_line_dim` values + `host_active_line_color` + service active-line underline/cursor fill block in `host_render.c` and core-local active-line/cursor draw in `host_input.c` + palette checks/PPM assertions; 161/165/167/168 own modeline label/draw border/column overlay/close icon; 155 owns output-view editable paths; 157 owns tab-bar removal/geometry; 162 owns global key routing. Coordinate named splits or serialize. Merged **128/124/129** palette/active-line/modeline baselines preserve-only; merged **113** (`bb5e1c0`) runner baseline preserve-only; **163/166** production-disjoint; merged **156** (`419d7ff`) baseline preserve-only. **Doc-only coordination:** README palette table/M7-T12 docs/test-numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **163** (launcher/profile-store + host_assist state), **166** (host_prompts + logic current_dir), merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
