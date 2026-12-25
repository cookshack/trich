# 167 — Column indicator overlay box top-right of editable panes (Bred `C<col>`)

Status: queued: ready (owner feedback 2026-12-25; planner sync #79) — owner: missing the column indicator Bred had (small overlaid box top right).
Priority: p1
Area: host editable renderer / cursor column overlay / geometry+hash+tests+docs
Verified against: main `1ff9bb6` (2026-12-25; planner sync #81; 156 done `419d7ff`, 113 done `bb5e1c0`; in flight 155/157; owner-feedback 161-168 ready; includes merged 107 `0221e7e`, 129/154/160 bases)
Touches: `host-wayland/{host_render.c (new column indicator geometry/draw near pane content/cursor overlay; no modeline border/close/label ownership),host_internal.h,README.md,TEST-COVERAGE.md,new focused column-indicator test,tests/161-per-pane-modelines.sh if overlap,affected PPM tests,host_unit_tests.c}`; no logic-go service changes (column derived from existing point/display-column helpers); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active output editable), **157** (in flight WIP `1577057`), **161** (modeline label), **164** (active-line/cursor color), **165** (modeline border), **168** (close-x icon) — **Split required (named functions):** 167 owns new column-indicator geometry/measure/draw/log/hash helper and its render call after pane content/cursor draw (overlay only, non-interactive); 161 owns `host_modeline_label`; 165 owns `host_draw_modeline_row`; 168 owns `host_draw_modeline_close_icon`/close slot; 164 owns palette/active-line/cursor; 155 owns output-view editable render; 157 owns tab-bar removal/geometry. Coordinate named function/test-hunk ownership or serialize. Merged **127/129** modeline geometry baseline preserve-only; **162/163/166** production-disjoint; merged **113/156** baselines preserve-only (162 host_input/commands). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **162** (host_input/commands), **163** (launcher/profile-store + host_assist state), **166** (host_prompts + logic current_dir), merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline/content geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner misses Bred's column indicator: a small box overlaid at the top-right of an editable pane showing the cursor's column (`C<n>`). It gives at-a-glance column position without taking content rows or stealing the modeline; native host currently has no such overlay.

## Current state

- Bred oracle: `~/src/bred/js/ed.mjs:634-637` builds `.bred-head-w` with `.bred-head-mid` (lint) and `.bred-head-end` containing `.bred-head-ed.bred-head-col` initialized `'C1'`; `js/wode-view.mjs:601-605` updates `col.innerText = 'C' + WodeBep.bepCol(view, head)` on selection/cursor changes. CSS `css/bred.css:1825-1855` positions `.bred-head-w` absolute at `top: var(--height-ml)` (below modeline), left/right inside pane, `.bred-head-end` has `background: var(--clr-fill)` and border (right/top style), `.bred-head-col` margin; it is an overlay, not layout flow, and hides/hover styles exist.
- Native host renderer (`host-wayland/host_render.c`) draws pane modeline/gutter/content/cursor/selection/Dir header/scrollbars/output footer, and computes active display column via `host_service_cursor_display_col()` / `core_cursor_line_col()`; there is no column indicator box/geometry/log/hash anywhere in host render or README.
- Must decide the exact native parity: display column or buffer column, 1-based (Bred `C1` initial), and how it behaves against horizontal scroll/wide chars/tabs (document choice and test it).

## Requirements

- Draw a small overlaid column indicator box at the top-right of the content area of the focused editable pane (service/core, including core/local fallback), styled like Bred `.bred-head-end` using palette fill (`status_bg`/`overlay_bg`) and border/text colors; overlay above content and below prompts/overlays/context menu, clipped to pane content, non-interactive to pointer hits (pass-through), hidden for non-editable surfaces (Dir/Code/output/special/utility) unless lead decides extended scope; never consume layout rows/reflow content or break scroll/viewport math.
- Text `C<col>` reflects the active cursor column (at least 1-based display/visual column consistent across tabs/wide chars/horizontal scroll; document whether raw byte/logical col or display col and align with Bred `C1` initial); update live on cursor movement/edit/pointer click/scroll/focus/theme/scale/resize/split; handle narrow/tiny panes safely (hide or shrink without overlap) and scale2/modern/solarized palettes.
- Include deterministic geometry fields in redraw/hash/logs where needed, partial vs full redraw parity, bounded/safe logs (no content/token leak), and update README/TEST-COVERAGE.
- Add focused PPM/unit test covering cursor col updates across motions/edits/tabs/wide chars/h-scroll, service+core panes, split focus swap, narrow/tiny/scale2/palettes, pointer click-through, overlay precedence with prompts/context menu, partial/full byte parity; preserve all existing modeline/cursor/selection/geometry tests.

## Acceptance

- New focused `tests/` column-indicator test PASS twice; affected 161/187/test-keys/host-unit tests PASS; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); PPM/log evidence for geometry, text, colors, click-through, narrow/scale2/split/theme; README docs.
- Report branch, commits, exact commands/results, evidence, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-167"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-167-column-indicator "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render function ownership against **155/157/161/164/165/168**; coordinate splits with lead.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
