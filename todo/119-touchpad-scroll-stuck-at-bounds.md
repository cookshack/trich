# 119 — Touchpad scroll stops after reaching top/bottom (cannot reverse/hold)

Status: queued: ready — owner feedback 2026-12-24: touchpad scroll stuck at top/bottom bounds (cannot reverse/hold); 101/106/111/116/120/121/125/127/064/070 merged baselines; no active workers; no active 119 worker
Priority: p1
Area: host pointer touchpad/axis async scroll pipeline / boundary clamp /
frame-sent unstick / tests
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_input.c,wayland-host.c,
host_render.c if redraw scheduling helper,host_internal.h if helper/state
field,README.md,tests/082-m8-touch-scroll.sh,tests/070-m7-touch.sh,
tests/091-core-editor.sh if scroll assertions,new focused touchpad/async
scroll test}`; optional `logic-go/view_ops.go` only if the boundary reply/
semantics need an additive no-op indication (no protocol mutation unless
documented/validated). No launcher/bench/Electron changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_internal.h/host_commands.c/host_prompts.c/host_special_views.c/host_processes.c/.h/tests163), **070** (`42a7704` host_render render overlays/host_special_views pointer parity/tests164), **101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC command/input/scroll keys; live **104** host_render/internal hint/scroll hunks; live **107** host_input isearch key dispatch vs 119 axis/scroll async queue/pump/handlers; live **108** host_internal/commands About hook; live **109** host_input/wayland pointer/PRIMARY vs axis/scroll; live **110** Assist scroll/partial geometry; live **117** host_render/internal/wayland palette/scroll helper; live **118** persistent view/input scroll; live **122** host_input/render/commands tab sections; merged **124** palette/theme baseline; live **098** logic-only service files (optional additive `view_ops.go` boundary reply coordinate with 098; production otherwise disjoint; docs/test numbering only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/scroll docs/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only service files; optional `view_ops.go` additive reply coordinate), **113** (runner files disjoint; docs/timing coordination), **107** (host_input named split isearch dispatch vs axis/scroll), **108** (host special_views/commands vs 119 host_input/wayland scroll disjoint), **117** if host_render/internal named split/avoided, **109** with named host_input split, **105** with host_input split; otherwise named splits/avoid. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve async scroll coalescing, frame_sent/present ordering, boundary no-op semantics, read-only/redaction, and canonical scroll tests. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
