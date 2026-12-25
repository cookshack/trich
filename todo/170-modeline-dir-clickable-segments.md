# 170 — Editable modeline dir link: each path element is clickable and opens that directory (Bred parity)

Status: in flight: agent/trich-todo-170-modeline-dir-links (branch pre-created at base `922271a`, no WIP commits yet; 2026-12-25; planner sync #91) — owner: clicking on the path in the modeline of an ed buf just stays there; it should be like Bred where each path element click goes to that dir; 172 merged baseline `49c7234`.
Priority: p1
Area: host editable/core modeline dir link / per-segment draw+hit+cursor+click / open-dir navigation / tests+docs
Verified against: main `c5a31e6` (2026-12-25; planner sync #91; 172 done `49c7234`; in flight 169 WIP `7edba53`, 171 WIP `2d4d49e`; 170 branch pre-created at base `922271a` no WIP; includes merged 155/156/157/161-168 baselines)
Touches: `host-wayland/{host_render.c (modeline right dir geometry/draw + new per-segment text/hit helpers, host_pane_modeline_geom/host_core_modeline_geom/host_draw_modeline_row/host_modeline_dir_text only),host_input.c (pointer click/hover/cursor dispatch around modeline close/pane hit paths only),host_internal.h (HostModelineGeom dir segment geometry/hit fields + helper declarations),README.md,TEST-COVERAGE.md,tests/191-modeline-basename.sh,tests/161-per-pane-modelines.sh,tests/172-goto-trich-cwd.sh if shared open-dir assertions,new focused modeline-dir-link test,affected PPM tests,host_unit_tests.c}`; no logic-go production changes required (reuse existing open-dir/requestPathAttempt absolute path; optional docs only); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **129/161/127** modeline geometry/dir-link/basename baseline and **147/106/166** open-dir/cwd/tilde path baselines preserve-only. **Split required:** **169** (in flight WIP `7edba53`) shares `host_render.c`/`host_internal.h` (`host_column_indicator_*` only); **171** (in flight WIP `2d4d49e`) owns `host_platform.c`/`wayland-host.c` startup present flow (avoid host_render modeline functions); 170 owns modeline dir segment geometry/draw/hit/cursor/click + modeline open-dir action; coordinate named function/test-hunk ownership or serialize. **172** merged (`49c7234`) close-x color baseline preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **171** if 171 stays in host_platform/wayland-host and avoids host_render/host_input; **169** only with named host_render/host_internal split; merged **155/156/157/161-169/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction (home-shortened display, safe path logs), 124 palette baseline, 127/129/161 modeline geometry/label contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback: clicking the directory path on the right of an editable buffer's modeline does nothing; Bred makes each path element its own link and clicking it opens that directory. Make the right modeline dir link interactive per element (while keeping the current home-shortened display).

## Current state

- Host modeline right dir is rendered as one tail-fitted string: `host_modeline_layout_right()` computes a single `g->dir_x/dir_y/dir_w/dir_h/dir_cols` (`host_render.c` ~3242-3450), `host_modeline_dir_text()` returns home-shortened `host_dir_short_home` text from `host_entry_current_dir`/core cwd (~3030-3115), and `host_draw_modeline_row()` draws `host_modeline_fit_tail(dir, g->dir_cols, ...)` as plain `pal->text_primary` text (~3690-3698) with no per-segment spans/colors/hit map.
- Pointer handling knows only pane focus/modeline close/icon hits: `host_input.c` click paths call `host_modeline_close_pane_at()` (~8267, 8295, 8440) and `host_modeline_pane_at()` (~8302, 8851) for focus; `host_modeline_pane_at()`/`host_pane_modeline_geom()` return pane-level rects, no dir segment hit or pointer hand cursor; `host_modeline_close_pane_at` handles only close slots. There is no modeline-dir click action/log.
- Bred oracle: `~/src/bred/js/ed.mjs:863-893 makeMlDir(dir)` splits `U.shortHome(Buf.prepDir(dir)).split('/')`, builds a span per path component with `{'data-path': fullAbsolutePath, 'data-run': 'open link'}` (`~` expands to HOME; `/` separators are non-link text), and `js/bred.mjs:746-755` `open link` calls `Open.link(path)` which opens directories in Dir view. Existing Trich Dir header already has clickable path segments (`host_dir_header_segment_*`/`host_dir_link_submit`) and open-dir supports absolute targets after 147/166; modeline has no equivalent.
- Host/core modeline dir may be truncated by `host_modeline_fit_tail()` on narrow panes; must decide/test clickable mapping when tail-fitted (visible text -> correct absolute prefix/segment) and preserve right alignment/`~` display.

## Requirements

- Render editable/core modeline right dir as per-segment clickable text (path components separated by `/`, `~`/home-shortened display preserved) with geometry and hit-testing from absolute segment paths; hover highlights/pointer cursor hand over clickable segments, regular cursor elsewhere (integrate 153 cursor refresh/reset), and pointer click on a segment opens that directory in the active pane (existing open-dir command/service request with absolute normalized path per 147/166/075; preserve split/pane focus and no mutation outside open-dir).
- Keep `~` expansion target = HOME absolute (or current dir canonical base), `~user`/escape/invalid attempts rejected safely; separators/`~` text behave like Bred (clicking a named component opens its absolute dir; root `/` component opens `/` if rendered/clickable; empty clicks no-op); modeline focus/close hit precedence unchanged (close slot/icon wins over dir segments; non-dir labels/read-only special views unchanged).
- Handle tail truncation/narrow/scale2/palettes/split/short pane/no-dir/empty dir/core/no-service: clickable only for rendered segment portions with correct target; preserve 129/161 right dir styling/alignment/geometry/logs/hash invalidation and no content/token/env leak in logs (log target safely or fingerprint).
- Update README/TEST-COVERAGE and add focused PPM/log/unit/pointer test covering each segment click, home `~`, nested path, narrow truncation, split focus, scale2/themes, cursor kind, open-dir request/response and no-op boundaries; keep 161/129/127 tests passing.

## Acceptance

- New focused modeline-dir-link test PASS twice; `tests/191-modeline-basename.sh`, `tests/161-per-pane-modelines.sh`, affected 127/129/153/172 tests and host-unit PASS twice; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); PPM/log evidence clicks for each segment/palette/scale2/narrow/split/core/service and pointer cursor; report branch, commits, exact commands/results, docs/residuals.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-170"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-170-modeline-dir-links "$WT" main`
  (reuse/reset if exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render/host_input splits vs 169/171/172 if launched together; coordinate with lead.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #90 (merged to main).
