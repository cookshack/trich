# 013 — Mouse text selection in editable views (drag, shift-click, double/triple click)

Status: done — merged on main as `8af9a5e55`.
Priority: p1
Area: editor input / pointer selection
Verified against: main `4d9639c12` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
`logic-go/{core.go,service.go,editing_test.go}` and
`slice/trich_slice.c` only if an atomic selection command is added;
`host-wayland/test-clipboard.sh` if copy-after-drag is covered there.
Conflicts: `wayland-host.c` pointer/input path; serialize with other host-wayland
cards, especially 012 (seq/input pipeline), 014 (Code pointer), 017 (overlay
pointer). Any Go/protocol addition must stay additive and coordinate with 011
and 012; preserve C/Go scenario parity and canonical contracts.

## Current state

`pointer_button` in `wayland-host.c` treats left press as `pointer_click` and
ignores release except ending scrollbar drags. `pointer_motion` only updates
hover/cursor and scrollbar drag (`host_sb_drag_motion`), never text selection.
`pointer_click` maps a cell to an offset and sends
`host_apply_command(h, "set-point", offset)` through `offset_for_text` (legacy)
or `host_pointer_click_windowed` (windowed, local cell widths + service
`view-point` fallback).

The Go core already supports marks/selection (`HasMark`, `Mark`, `MarkActive`
in `core.go`; commands `set-mark`/`mark-set`, `unset-mark`, `mark-exchange`;
`editkeys.go` maps mark through edits; rendering uses
`host_service_selection_line`/`host_draw_selection_span` and core selection).
The C slice mirrors mark behavior. There is no pointer gesture that sets an
anchor and extends the point: no drag selection, shift-click, double-click word,
or triple-click line. Electron Bred gets CodeMirror mouse selection (click sets
cursor, press-drag selects, double-click word, triple-click line, shift-click
extends) as its editing oracle.

## Requirements

- In editable service views (legacy and negotiated `--windowed-view`) and the
  core/scenario editable buffer:
  - A plain left click still sets point and clears any active mark/selection
    (single-click behavior unchanged).
  - Press + drag from an editable text cell sets the anchor at the press offset
    and moves point/selection to the current cell as the pointer moves, across
    lines and newlines. Selection direction follows the pointer; release ends
    the drag and leaves the selection active for copy/cut/typing.
  - Shift-click extends from the existing selection anchor (or previous point
    when no mark is active) to the clicked point instead of discarding the
    selection.
  - Double-click selects the word/glyph run under the pointer; triple-click
    selects the line (newline semantics should match Electron/CodeMirror
    selection behavior; document exact choice in README/tests).
  - Use the pointer `time`/position from the Wayland events for multi-click
    detection rather than real sleeps/timers; keep motion/click script tests
    deterministic.
  - Respect display-cell geometry (wide/combining/UTF-8 chars, tabs, horizontal
    `scroll.x`, window `start_line`/`first_line` offsets, scale/margin). Windowed
    views use local visible line text or existing `view-point` capability; keep
    graceful no-op/unsupported behavior when a target line is not available.
  - Drag past the pane edge may clamp to the visible viewport (auto-scroll is
    optional; if implemented keep it deterministic and frame-safe under 012).
- Only initiate text selection from editable text, not from tabs, scrollbars,
  window controls, pane borders, prompts/overlays, Dir rows, Code rows, or
  output; preserve all existing click precedence and Dir/Code/execute/Buffers/
  Options/confirm behavior. Release/motion outside the pane must not dispatch
  stray set-point/mark requests.
- Selection commands:
  - Prefer a single atomic apply operation if two commands (`set-point` +
    `mark-set`) would race or cost extra round trips under 012's seq policy; an
    additive apply command (for example set-selection with anchor/point) must
    be implemented identically in Go core/service and the C slice, covered by
    parity/scenario tests, and must not add fields to canonical
    `.state`/`.frame`/`.trace` contracts beyond existing mark/point state.
  - Keep existing `set-point`, `mark-set`, `mark-unset`, `mark-exchange`, copy/
    cut/paste behavior intact; after drag selection, `A-w`/`C-w` operate on the
    exact selected region and `C-g`/Escape clears it.
- Tests:
  - Add deterministic script/test hooks (for example `pointer-down`,
    `pointer-move`, `pointer-up`, `drag-at x1 y1 x2 y2`, multi-click helper;
    `click-at` already exists) so headless Weston tests can exercise press,
    drag, shift-click, double/triple-click without wall-clock timing.
  - Cover core and service (legacy + windowed) selection pixels/logs/point/mark
    offsets, multi-line drag, wide/combining/tab cells, scrolled x/y and window
    `start_line`, click clear, copy/cut after drag, drag ending outside/no
    stray requests, shift/double/triple semantics, and non-editable surfaces
    unaffected. Run existing pointer/Dir/Code/execute/prompt regression
    assertions.
  - If touched, add C/Go parity scenarios for the new apply command and keep
    contract checks green.
- Update `host-wayland/README.md` pointer/selection notes and log format only
  additively; keep logs escaped and bounded (no buffer text leaks).

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-clipboard.sh`, `test-editops.sh`, and `test-keys.sh`.
- If Go core/slice changed, `logic-go/test.sh` (or the relevant Go
  unit + scenario/contract parity checks plus C slice build) passes; report the
  exact commands.
- Report branch, commit hash, commands/results, key log/PPM evidence, and any
  real-seat pointer-only limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-013"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-013-mouse-select "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
