# 119 — Touchpad scroll stops after reaching top/bottom (cannot reverse/hold)

Status: queued: ready — owner feedback 2026-12-24: "once i reach the top/bottom
with touchpad scroll it stop moving (whatever direction i try scroll)".
Priority: p1
Area: host pointer touchpad/axis async scroll pipeline / boundary clamp /
frame-sent unstick / tests
Verified against: main `fb2d95e1c` (2026-12-24; in `host_input.c`
`host_scroll_async_dispatch()` sets `h->scroll_async_frame_sent = 1` when it
sends `view-scroll`; `host_scroll_async_pump()` returns early while
`scroll_async_frame_sent` is set; `host_platform.c` resets
`scroll_async_frame_sent = 0` only in `present_frame()`; a boundary
`view-scroll` clamps to the same `y` in `logic-go/view_ops.go`
`handleViewScroll()`, so the service response's visible hash can be unchanged,
`host_pump_service()` skips redraw, no present happens, and
`scroll_async_frame_sent` remains stuck at 1. Subsequent touchpad/axis deltas
including reverse direction queue into `scroll_async_pending_dy` but cannot
dispatch until an unrelated redraw/present, matching the reported stuck-at-
top/bottom behavior. Existing `tests/082-m8-touch-scroll.sh` covers fling
stopping at bounds but not reversing/continuing after a boundary no-op reply.)
Touches: `host-wayland/{host_input.c,wayland-host.c,
host_render.c if redraw scheduling helper,host_internal.h if helper/state
field,README.md,tests/082-m8-touch-scroll.sh,tests/070-m7-touch.sh,
tests/091-core-editor.sh if scroll assertions,new focused touchpad/async
scroll test}`; optional `logic-go/view_ops.go` only if the boundary reply/
semantics need an additive no-op indication (no protocol mutation unless
documented/validated). No launcher/bench/Electron changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** merged **099** (`14e3bfa26`) owns
top sort key handling/process commands/input/tests131-132; touchpad axis async
scroll recovery is in host_input.c `host_scroll_async_*`/axis handlers and
wayland-host.c service scroll plumbing, not top keymap functions — named
split required if 099 touches `host_input.c` around scroll (it should not);
README test numbering doc-only. Active **101** owns Man heading draw/palette in
host_render.c/host_internal.h; 119 only touches host_render if a scroll redraw
helper is needed — split required for host_render/internal hunks; docs only.
Active **111** touches logic-go restore/service/socket/PROTOCOL/test.sh; 119 is
host scroll only (optional view_ops.go boundary reply additive) — production
disjoint (doc/test numbering only). Queued **107** touches `host_input.c`
isearch exit/status and `host_render.c`; split required if both edit
host_input.c (107 owns overall key/isearch dispatch; 119 owns pointer
axis/async scroll queue/pump/handlers), else serialize. Queued **109** owns
host_input/trich-host pointer button/PRIMARY clipboard path; split required
named (109 owns BTN_MIDDLE/clipboard; 119 owns axis/touchpad async scroll
queue/frame-sent/pump); tests coordination. Queued **110/115/116/118** touch
`host_input.c`/`wayland-host.c`/`host_render.c`/README/tests for assist/keys/
Dir; split required named sections or serialize. **Doc-only coordination:**
host README/scroll docs and test numbering/PPM baselines. **Parallel-safe
with:** merged **101** (`f160d4391`), **111** (production disjoint; README/test numbering
only); queued **098** (logic-only view model except optional view_ops boundary
reply coordinate), **114** (sample content/test096/142 disjoint), **117**
(pane chrome host_render/internal palette if split; otherwise coordinate),
and host cards that do not edit host_input.c/wayland-host.c scroll paths.
Preserve touchpad/wheel/high-res axis accumulation, burst clamps, fling
velocity/bounds/distance/time caps, cancel-on-new-input/button/key, horizontal
safety, async scroll coalescing/one-inflight conflict retry, service
`view-scroll` bounds/clamping and logs, canonical fixtures, and redaction/
non-leak. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
