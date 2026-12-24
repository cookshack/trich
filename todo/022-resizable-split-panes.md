# 022 — Resizable split panes/frames with divider drag and persisted ratios

Status: done — merged on main as `611146239` (split ratios/resize op + host divider drag; 52/52 logic-go, 121-pane-resize twice, full host 60/60 PASS)
Priority: p2
Area: layout / pointer / restore
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{views.go,view_ops.go,restore.go,service.go,PROTOCOL.md,*_test.go,*check.mjs}`;
`host-wayland/{service-client.c,service-client.h,wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
`host-wayland/test-keys.sh` / pointer script hooks as needed.
Conflicts: logic-go layout/restore serialize with 003/011/018; host pointer/
layout path serialize with 013/014/017 and active UI work. Keep canonical
`.state`/`.frame`/`.trace` contracts unchanged; restore schema changes must be
additive/backward-compatible; don't edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Native layout is a binary split tree (`logic-go/views.go`: `treeNode` with
`Orientation` and two `Children`, `paneState` leaves; `buildLayout` computes
rects and currently hardcodes 50/50 splits for both `vertical` side-by-side
frames and `horizontal` stacked panes). Restore nodes (`restore.go`
`restoreLayoutNode`/`restoreNodeFromLayout`) carry kind/id/orientation/
children/tabs/scroll/history but no ratio/weight. Host parses pane rects from
the view layout (`service-client.c` `parse_layout_node`) and draws a 1-cell
`pane_divider` border, but `pointer_click`/`pointer_motion`/`pointer_button`
have no divider hit-test or drag state; only scrollbar drags and window-edge
resize exist. There is no split resize request (pane actions support
`split`, `focus`, `close`, `max` only).

Electron Bred oracle: `js/frame.mjs` gives side-by-side frames a draggable
`framesep` (`cursor: col-resize`) that updates percentage widths live,
preserves minimum practical widths (only resizes when active neighbors can give
way), and updates layout/drag spacer; Electron stacked panes stay fixed, but
native already exposes both orientations as split nodes. Owner workflow
benefits from resizing Code/editor/Dir panes so the cockpit isn't forced to an
equal split.

## Requirements

- Layout ratios (`logic-go`):
  - Add a per-split first-child fraction/weight (default `0.5`, bounded range
    such as 0.1–0.9 or min 2 cells per pane) to `treeNode` and use it in
    `buildLayout` for both orientations; clamp against tiny window/pane sizes
    so no pane gets zero/negative cols/rows. Default layouts must be byte/
    geometry-identical to current 50/50 output so existing view/layout/golden
    tests pass unchanged.
  - Add additive window/service `pane` action `resize` (or equivalent
    validated op; update `PROTOCOL.md` additively) that targets a split node
    deterministically (e.g. split id/path or resolved divider adjacency from
    active/focus pane + orientation/edge and delta or requested fraction),
    validates bounds/role (`edit` only, read-only denied with no mutation),
    updates ratio, bumps seq/publishes snapshot, and returns safe structured
    errors for stale/unknown targets. Define split-node addressing
    deterministically across close/split/max operations (may add stable split
    IDs or child-path indexing in layout/restore; additive view fields only).
  - Restore compatibility: old restore layouts without ratios default 0.5;
    new additive optional ratio/weight field saved and validated (bounded,
    no NaN/infinite, missing children defaults safe); restore tests/
    `restore-state-check` updated; close pane collapses sibling preserving its
    ratio where applicable; new split keeps previous pane view behavior and
    starts 0.5; pane max/close unaffected.
  - Unit tests: ratio layout geometry horizontal/vertical, min-size clamp,
    resize validation/roles/conflict/no-mutation, close/split interactions,
    restore old/new roundtrip/contract checks; no `.state`/`.frame`/`.trace`
    changes.
- Host pointer/UI (`host-wayland`):
  - Hit-test rendered split dividers (from layout tree/rects, orientation and
    scale/margin/line_h geometry) with a small grab bandwidth around the
    divider; pointer press on a divider starts divider drag instead of pane
    click/selection/scrollbar/etc; motion sends bounded coalesced resize
    requests with base_seq and live updates rects/rendering; release ends drag
    and leaves final ratio committed (no dropped final state under 012 seq
    policy; avoid sending per-pixel blocking requests if it stalls input —
    throttle/coalesce while keeping final state correct). Handle pointer leave/
    focus loss/cancel safely resetting drag state with no stray requests.
  - Pointer cursor feedback over divider (use resize/cursor kind if cursor
    theme supports; update `HOST_CURSOR_KIND_*`/`host_cursor_desired_kind` and
    cursor log/tests; fallback to pointer/default without breaking existing
    cursor tests). Divider drag must not interfere with window-edge resize,
    tab drag, scrollbar drag, prompt/overlay clicks, or pane focus (click on
    divider without drag is a no-op/consumed, not a pane click).
  - Script hooks for deterministic tests: reuse/extend pointer drag hooks (if
    card 013 added drag helpers, coordinate; otherwise add minimal
    `pointer-down/move/up` or `pane resize` script helpers) to drive divider
    drags in headless Weston. Add tests for vertical and horizontal divider
    hit/motion/release, live/requested pane geometry, PPM change, clamped
    min-size, scrollbar/tab/editable click precedence unaffected, cursor
    probe/log, window/pane split/close/max regressions, restore ratios.
- Update `host-wayland/README.md` and `PROTOCOL.md` docs; keep logs escaped/
  bounded and token non-leak checks green.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-editops.sh`).
- `logic-go/test.sh` (or full Go tests + layout/restore/protocol
  checks) passes; report exact commands.
- Report branch, commit hash, commands/results, log/PPM/cursor evidence, and
  any real-seat pointer-drag limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-022"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-022-pane-resize "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
