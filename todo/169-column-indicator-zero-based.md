# 169 — Column indicator is 0-based: flush left shows `C0` like Bred

Status: done 2026-12-25 — merged `2f79efc` (rebased 7edba53/e306896 onto 1d983e0): column indicator now 0-based (`C0` flush left, `C1` col1, `C10` col10, negative clamp 0; service/local geometries pass col0 directly, log/hash consistent, box width/right alignment 2/3+ chars preserved); updated host_unit 1203/0 checks, focused 198-column-indicator 0-based probes/click-through/palettes/scale2/core/hash parity, 075 dark-core C0 probe, host_internal comment + README/TEST-COVERAGE. Worker gates: build PASS, host_unit 1203/0, 198/075/197/191/129 twice PASS, full check attempts hit unrelated 050/030/126 flakes (all passed standalone); lead post-rebase host_unit 1267/0, focused 198 PASS + 075 PASS after one duplicate-pane flake rerun, canonical rebuilt fresh, tiers unchanged (209/159). Residual: headless Weston only; external consumers of col= now 0-based.
Priority: p1
Area: host column indicator overlay / display-column indexing / unit+PPM tests+docs
Verified against: main `c5a31e6` (2026-12-25; planner sync #91; 172 done `49c7234`; in flight 169 WIP `7edba53`, 171 WIP `2d4d49e`; 170 branch pre-created at base `922271a` no WIP; includes merged 155/156/157/161-168 baselines)
Touches: `host-wayland/{host_render.c (host_column_indicator_geom + service/local geometry callers + column-indicator log only),host_internal.h (HostColumnIndicatorGeom comment if needed),README.md,TEST-COVERAGE.md,host_unit_tests.c,tests/198-column-indicator.sh,affected PPM probes (075/197/198) }`; no logic-go service/PROTOCOL changes; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **167** (`f797391`) column indicator `host_column_indicator_*` is the direct baseline to modify. **Split required:** **170** (in flight/pre-created branch `agent/trich-todo-170-modeline-dir-links`, base `922271a`) shares `host_render.c`/`host_internal.h` modeline dir geometry/draw/hit; **171** (in flight WIP `2d4d49e`) owns `host_platform.c`/`wayland-host.c` startup present flow (avoid host_render column functions); 169 owns only `host_column_indicator_geom`/`host_column_indicator_service_pane_geom`/`host_column_indicator_local_geom`/column-indicator log + unit/198/075/197 assertions; 170 owns modeline dir segments/hit; 171 owns startup present correctness; 172 merged baseline `49c7234` preserve-only; coordinate named function/test-hunk ownership or serialize. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **171** if 171 stays in host_platform/wayland-host and avoids host_render column functions; **170** only with named host_render/host_internal split; merged **155/156/157/161-168/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback: when the cursor is flush with the left text border the column indicator should read `C0`, matching Bred's 0-indexed column. Native host currently shows `C1` for the first column.

## Current state

- `host-wayland/host_render.c`: `host_column_indicator_geom()` clamps `col = display_col < 1 ? 1 : display_col` and formats `snprintf(g->text, ..., "C%d", col)` (`~11210-11226`). Both geometry callers pass `col0 + 1` (`host_column_indicator_service_pane_geom` ~11361 and `host_column_indicator_local_geom` ~11451), and `host_column_indicator_scene_hash`/logs carry `g->col`/`g->text`.
- Bred oracle: `~/src/bred/js/wode-bep.mjs:5-11` `bepCol(view,bep) { line = view.ed.state.doc.lineAt(bep); return bep - line.from }` (0-indexed), and `js/wode-view.mjs:601-605` sets `.bred-head-col` to `'C' + WodeBep.bepCol(...)`, so flush left is `C0`; `js/ed.mjs:634-637` initializes the placeholder `'C1'` before first update only.
- Tests currently encode 1-based: `host-wayland/tests/host_unit_tests.c:2050+` expects `g.col=1`/`C1` when passed `display_col=1` and clamps `0` to `C1`; `host-wayland/tests/198-column-indicator.sh` asserts `C1`/`C11`/`C9`/`C2` etc; `tests/075-m7-theme.sh` probes column-indicator geometry/PPM.

## Requirements

- Make the visible column indicator 0-based: display column 0 (flush with left text border) shows `C0`; column 1 shows `C1`; column 10 shows `C10`. Pass the 0-based display col from service/core/local geometry (remove `col0 + 1`), clamp negative values to 0 (not 1), and keep `g->col`/log fields consistent with the visible 0-based text.
- Recompute box width/right alignment for 2+ digit values (`C0`..`C9` 2 chars, `C10`+ 3+ chars) and preserve overlay geometry/clipping/visibility on narrow/tiny panes, split focus, scale2, themes, hscroll/wide/tab columns, redraw/hash invalidation, and non-interactive pass-through.
- Update unit tests, focused `tests/198-column-indicator.sh` expectations/step probes, 075/197 PPM probes and README/TEST-COVERAGE docs to the 0-based contract; keep the Bred placeholder/C0 contract documented.

## Acceptance

- `tests/198-column-indicator.sh`, affected 075/197 probes, host-unit tests and `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS (focused twice, full once; document unrelated reruns); PPM/log evidence flush-left `C0`, col1 `C1`, col10 `C10`, wide/tab/hscroll, all palettes/scale2/narrow/split/core/service; report branch, commits, exact commands/results, docs updates, residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-169"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-169-column-zero "$WT" main`
  (reuse/reset if exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render/test splits vs 170/171/172 if launched together; coordinate with lead.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, PPM/log evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #90 (merged to main).
