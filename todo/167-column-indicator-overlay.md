# 167 — Column indicator overlay box top-right of editable panes (Bred `C<col>`)

Status: done 2026-12-25 — merged `f797391` (rebased dd9cc7e/425c9d6 onto c048c66): new `host_column_indicator_*` geometry/service/local draw/scene-hash/log helpers in host_render.c + host_internal.h, overlay `C<col>` top-right of focused editable pane content (1-based display col with tabs/wide/combining/h-scroll; hidden unfocused/non-editable/narrow/tiny; non-interactive click-through; below prompts/overlays/context menu; above content/cursor; no layout rows/viewport change; palette tokens overlay_bg/overlay_border/text_emph; bounded safe logs + partial/full hash parity), new focused `tests/198-column-indicator.sh` 4-palette/scale2/split/core/prompt/context-menu PPM evidence + host_unit geometry checks, README/TEST-COVERAGE. Worker gates: build PASS, host-unit 1203/0 twice, 198 PASS twice, 195/197/129/127/196/187 etc PASS; lead post-rebase build/host-unit 1203/0, 198 PASS, canonical rebuilt fresh, ops tiers 198 (212/162). Residual: service-local n_panes==0 fallback not separately E2E; uses existing overlay palette tokens; full suite pending 157 no-tab baseline.
Priority: p1
Area: host editable renderer / cursor column overlay / geometry+hash+tests+docs
Verified against: main `457eeab` (2026-12-25; planner sync #84; 162 done `ee3fc7f`, 164 done `72b15eb`, 165 done `8c17e40`; in flight 157/167; no ready queued cards; includes merged 155/161/163/166/168/156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_render.c (new column indicator geometry/draw near pane content/cursor overlay; no modeline border/close/label ownership),host_internal.h,README.md,TEST-COVERAGE.md,new focused column-indicator test,tests/161-per-pane-modelines.sh if overlap,affected PPM tests,host_unit_tests.c}`; no logic-go service changes (column derived from existing point/display-column helpers); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `3bc6c48`) — **Split required:** 167 owns new column-indicator geometry/measure/draw/log/hash helper and its render call after pane content/cursor draw (overlay only, non-interactive); 157 owns tab-bar removal/geometry/no-tab test adaptations; coordinate named function/test-hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **162** (`ee3fc7f`) global keys, **164** (`72b15eb`) palette/active-line/cursor, **165** (`8c17e40`) modeline fill, **168** (`48aebf9`) close-x, **163/166/156/113/107/129** baselines preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (157 shares host_render via named split); merged **155/161/162/163/164/165/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline/content geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
