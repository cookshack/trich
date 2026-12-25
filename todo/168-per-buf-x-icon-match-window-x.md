# 168 — Per-buffer close x icon matches the window close x icon

Status: done 2026-12-25 — merged `48aebf9` (rebased 9a9978a/d0a674f + renumber 48aebf9 onto b36e48b): shared `host_draw_close_x_glyph()` uses window control radius/stroke/optical geometry and SYN_ERROR color for window close, modeline close, Dir header close; visibility/focus/hover/narrow/split/scale2/clip actions preserved; host_unit compares pixel masks/colors across 4 palettes scale1/2; new focused `tests/195-close-x-icon-match.sh` PPM/log evidence, README/TEST-COVERAGE. Worker gates: build PASS, host-unit 1048/0 twice, focused 195/129/127/157 PASS twice, 191 modeline PASS; lead post-rebase build/host-unit PASS + canonical rebuilt fresh, tiers manifest 195 (207/157). Residual: old larger non-red close glyph expectations elsewhere may need review; 150/161/078 zero-tab baseline pending 157.
Priority: p1
Area: host close-x glyph sharing / modeline + Dir header close slots vs window control icon / tests+docs
Verified against: main `082da0d` (2026-12-25; planner sync #82; 163 done `d8b2e4c`, 166 done `0ae213e`; in flight 155/157; ready 161/162/164/165/167/168; includes merged 156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_render.c (host_draw_modeline_close_icon + close-slot callers only),host_platform.c (draw_window_controls close icon shared helper),host_internal.h,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,tests/129-modeline*.sh if present,new focused icon test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active output editable), **157** (in flight WIP `1577057`), **161** (modeline label), **164** (active-line/cursor color), **165** (modeline border), **167** (column indicator) — **Split required (named functions):** 168 owns `host_draw_modeline_close_icon` / shared close-x glyph helper + close-slot icon draw in modeline and Dir header; 161 owns `host_modeline_label`; 165 owns `host_draw_modeline_row` fill/border; 167 owns column overlay; 164 owns palette/active-line/cursor; 155 owns output-view editable render; 157 owns tab-bar removal/geometry. merged **163** (`d8b2e4c`) launcher/host_assist and **166** (`0ae213e`) host_prompts/current_dir baselines preserve-only; **162** (host_input/commands) production-disjoint; merged **113/156** baselines preserve-only. Coordinate named function/test-hunk ownership or serialize with host_render cards. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **162** (production disjoint); merged **163/166/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline/close/hit geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner sees two different X icons: the window titlebar close control and the per-buffer/dir-header close x. Make the per-buffer x use the same icon (shape/stroke/color/visual size) as the window x icon so the close affordances are visually consistent. Bred uses `img/x.svg` for the pane close (`.bred-close > img` in `js/pane.mjs:415-417`), matching its other x glyphs.

## Current state

- Window controls (`host-wayland/host_platform.c` `draw_window_controls`, ~189-312): close is index 3, drawn procedurally with `buf_set_color` in `pal->syntax[SYN_ERROR]` (red) using an `r`/`t`/`d` diagonal loop (`cx+t+d, cy±t`) inside the top-right control slots; window control geometry/hit is `host_window_control_at`/`host_window_control_action`.
- Per-buffer/modeline and Dir header close (`host-wayland/host_render.c` `host_draw_modeline_close_icon`, 3636-3664; callers at 3773-3790 modeline and 10327-10343 Dir header): separate procedural X using `host_icon_fill`, color `focused ? pal->text_emph : pal->text_primary` (not the window close color), thickness/size computed separately (`t = 2*s`, capped size/5) and centered in the close slot. Unit test `host_unit_tests.c:694` covers the modeline helper.
- Owner wants the same icon: unify glyph drawing/color treatment while preserving per-buffer visibility rules (focused/hover, hidden on narrow panes), close hit geometry, Dir header close slot, and window control hit/action.

## Requirements

- Extract/share one close-x glyph renderer (geometry/stroke/color source) used by `draw_window_controls` close control and `host_draw_modeline_close_icon` callers (pane modeline + Dir header close slot); per-buffer x matches window x in stroke shape/thickness, optical size, and color token (`SYN_ERROR`/documented equivalent, including focused/unfocused/hover treatment if distinct — document any hover/focus variation and test both). If Bred parity differs for modeline `.ml-close` placeholder vs `.bred-close`, explain in card report; owner request is explicit visual match to window x.
- Preserve scaling (`scale=1/2`), clipping to slot/pane, slot/close visibility (`host_modeline_close_visible`, focused/hovered pane, narrow pane hide), Dir header close slot/clear icon spacing, hit targets and actions (`close buffer`/Dir close), redraw/hash fields, and PPM parity; no geometry/hit regressions in 129/161/127.
- Update unit tests/PPM probes/docs; add focused test comparing rendered close icon pixels/color between window control and per-buffer modeline/Dir header across palettes/focus/scale2/narrow/split, and asserting click actions still work.

## Acceptance

- Focused icon test + affected 129/161/127 tests/host-unit tests PASS twice; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); PPM/log evidence comparing window vs per-buffer icon pixels/color/scale/narrow/split and close actions; README docs.
- Report branch, commits, exact commands/results, evidence, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-168"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-168-close-icon "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render function ownership against **155/157/161/164/165/167** and coordinate host_platform split with **163** if active.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
