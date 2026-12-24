# 119 — Touchpad scroll stops after reaching top/bottom (cannot reverse/hold)

Status: queued: ready — owner feedback 2026-12-24: touchpad scroll stuck at top/bottom bounds (cannot reverse/hold); 101/106/111/116/120/121/125/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 119 worker
Priority: p1
Area: host pointer touchpad/axis async scroll pipeline / boundary clamp /
frame-sent unstick / tests
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_input.c,wayland-host.c,
host_render.c if redraw scheduling helper,host_internal.h if helper/state
field,README.md,tests/082-m8-touch-scroll.sh,tests/070-m7-touch.sh,
tests/091-core-editor.sh if scroll assertions,new focused touchpad/async
scroll test}`; optional `logic-go/view_ops.go` only if the boundary reply/
semantics need an additive no-op indication (no protocol mutation unless
documented/validated). No launcher/bench/Electron changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** top/processes/options host_input/commands/render/tests sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared host files require named function/hunk split or serialize; 119 owns `host_input.c` `host_scroll_async_*`/axis handlers, `wayland-host.c` service scroll plumbing, optional redraw helper/internal field/tests082/070/091/new focused test — named function/hunk split with 064/070 or serialize. **Split required (named sections):** **103/105** VC command/input/scroll keys; **104** host_render/internal hint/scroll hunks; **107** host_input isearch key dispatch vs 119 axis/scroll async queue/pump/handlers; **108** host_internal/commands About hook; **109** host_input/wayland pointer/PRIMARY vs axis/scroll; **110** Assist scroll/partial geometry; **117** host_render/internal/wayland palette/scroll helper; **118** persistent view/input scroll; **122** host_input/render/commands tab sections; **124** host_internal/render/wayland theme sections; **098** logic-only service files (optional additive `view_ops.go` boundary reply coordinate with 098; production otherwise disjoint; docs/test numbering only). Merged **101/106/111/116/120/121/125/127** preserve scroll/modeline/current-dir/tab/display behavior. **Doc-only coordination:** README/scroll docs/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only service files; optional `view_ops.go` additive reply coordinate), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **108** (host special_views/commands vs 119 host_input/wayland scroll disjoint), **117** if host_render/internal named split/avoided, **103** if host_input split; otherwise named splits/avoid. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve async scroll coalescing, frame_sent/present ordering, boundary no-op semantics, read-only/redaction, and canonical scroll tests. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Fix the touchpad scroll deadlock at top/bottom boundaries so reaching the top
or bottom never stops subsequent touchpad/wheel scroll input: reversing or
continuing in the valid direction must move immediately, without requiring an
unrelated redraw or key/click, and without spinning/extra redraws while
genuinely pegged at a bound.

## Current state (verified on main `fb2d95e1c`)

- `host-wayland/host_input.c`:
  - `host_scroll_async_dispatch()` sends `view-scroll` with coalesced `dy/dx`
    and sets `h->scroll_async_frame_sent = 1` (line ~624);
  - `host_scroll_async_pump()` returns 0 while `scroll_async_frame_sent`
    (line ~641), so new axis events only add to `scroll_async_pending_dy/dx`;
  - `host_scroll_async_complete()` clears `scroll_inflight` on response
    (requeues only `conflict` replies), but does not clear/repump the
    frame-sent gate;
  - touchpad finger/continuous axis events feed `axis_pending_dy`, flush
    `host_scroll_flush()` -> async queue or sync `host_scroll_by()`, and fling
    tick uses `axis_scroll_at_bound()` to stop a fling at bounds.
- `host-wayland/host_platform.c`: `present_frame()` clears
  `scroll_async_frame_sent = 0` (line ~3113) only when an actual frame is
  presented. `host_pump_service()` (`wayland-host.c`) skips
  `redraw_needed = 1` when the view visual hash is unchanged — exactly what
  happens when `logic-go/view_ops.go handleViewScroll()` clamps `y`/`x` at the
  top/bottom boundary and replies with the same scroll position. Result: no
  present, `scroll_async_frame_sent` stays 1, and queued reverse/continuing
  deltas never dispatch.
- `host-wayland/tests/082-m8-touch-scroll.sh` tests fling stop at
  bounds and async coalescing, but lacks a regression that hits top/bottom
  (including boundary clamp no-op reply) then scrolls back/continues with
  touchpad axis input.

## Requirements

- Break the frame-sent/inflight coupling so an async scroll response that
  produces no visual change (boundary clamp/no-op `view-scroll`) still allows
  the next queued `scroll_async_pending_dy/dx` delta to dispatch: clear or
  bypass `scroll_async_frame_sent` appropriately on completion/no-visual-change
  or when new axis input is queued after a no-op response, without double-
  presenting unchanged frames or busy-looping when repeatedly scrolling outward
  at a bound. Preserve one-inflight semantics, coalescing, conflict retry
  (`base_seq`), and frame pacing; do not lose opposite-direction deltas queued
  behind a boundary reply. Verify both async/windowed scroll mode and sync
  fallback paths (including direct `axis` flush, fling, wheel, and script
  axis-at/axis-stop).
- Ensure touchpad/fling behavior remains correct at bounds: outward fling
  stops cleanly as before, but a subsequent inward/reverse gesture (new axis
  input) must cancel/clear fling state and move away from the boundary
  immediately; reaching top/bottom during a continuous touchpad gesture or
  after a clamp reply must not wedge subsequent input in either direction.
  Horizontal axis paths and y/x coalescing should not regress; logs should
  remain bounded/redacted and preserve existing scroll_tick/axis_flush/
  host_scroll_async/host_scroll_summary semantics (additive reason/status only
  if useful).
- Add focused regression coverage (extend `tests/082-m8-touch-scroll.sh` and/
  or new uniquely numbered host test) that scrolls a long buffer/Dir/special
  view with touchpad axis input to top and bottom, continues outward at each
  bound (service clamp/no-op reply, no stuck pending state), then reverses and
  verifies visible/`first_line`/`scroll_y` movement without any unrelated
  redraw; cover fling hit-bound then reverse gesture, async coalesced queue
  across the boundary, and verify no busy redraw loop while pegged (bounded
  request/frame counters). Update README/scroll docs if behavior/log details
  change.

## Acceptance

- Reproduce the bug in a scripted touchpad test before the fix and show it
  passes after: at top or bottom, continued outward touchpad input followed by
  reverse/continuing direction moves the viewport immediately (no key/click/
  redraw needed), with correct final `first_line`/`scroll_y`/`scroll_x` logs.
- Existing `tests/082-m8-touch-scroll.sh`, `tests/070-m7-touch.sh`, focused
  core scroll tests, and new regression pass twice; full
  `make -C host-wayland check` passes. Report branch, commit, exact
  test/log/PPM evidence, before/after repro, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-119"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-119-touchpad-scroll-bounds "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
