# 014 — Clickable Code rows and row actions

Status: done — merged on main as `f846efa60`.
Priority: p1
Area: Code cockpit / pointer
Verified against: main `4d9639c12` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh,test-keys.sh,README.md}`;
`logic-go/{opencode.go,view_ops.go,service.go,PROTOCOL.md,code-row-check.mjs,code-ux-check.mjs}`
only if preserving/activating specific actions needs an additive request shape.
Conflicts: host `wayland-host.c` serialize with 012/013/017 and active
host-wayland work; logic-go `service.go`/`view_ops.go` serialize with 011/012.
Keep canonical `.state`/`.frame`/`.trace` untouched; no edits to
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Code views are service entries with `kind:"external-stream"` and rows built by
`logic-go/opencode.go` (`addLine`/`addMultiline`): rows have `id`, `kind`,
`text`, optional `cells`, and an `actions` array. Permission rows carry three
actions (`Allow once`, `Always allow`, `Reject`), question rows carry `Skip`
(and answer/focus actions elsewhere), tool/diff rows carry `open-file` exact
line/col actions, and tool-error rows may focus a session. The host parses
rows in `service-client.c` (`parse_view_rows`, `parse_row_actions`); note
`parse_row_actions` currently keeps only the first action op/label plus the
first `open-file`/`focus` fields.

Keyboard Code paths already work through `host_code_key` and window requests
(`code-row` move/select/activate; permission `y`/`a`/`n`; question `q`/Esc;
open-file; focus fallback), with selection tracked by row id and preserved
across live updates. `pointer_click` currently handles pane tabs/focus,
Dir, output, editable text, scrollbars, execute overlay, Buffers/Options,
and confirm dialog, but after pane focus it has no branch for Code rows: a
click inside the Code transcript does nothing. Electron Bred's Code view is
click-driven (`ext/code/code.mjs` rows, diff/open links, permission buttons,
question options/buttons, message links/actions), so missing Code click
activation is an owner-visible gap for the primary cockpit.

## Requirements

- In a Code transcript pane, map a left click on a rendered line to the
  corresponding `ServiceRow` using the same pane geometry as rendering
  (margin/scale, tabs/title row offset, `first_line`/scroll, windowed or legacy
  lines). Focus the pane if needed, then select that row with the existing
  `code-row` `select` request using `row_id` when available (fallback to
  index/global row), logging `source=pointer`. Clicking the header/tab strip,
  blank space, or no row must consume safely with no mutation.
- Activating the clicked/selected row:
  - Clicking a row with an open-file/action link (diff/tool/action row) or
    double-clicking the row should run the same action as Enter/`code-row
    activate` (open-file with exact line/col, or focus session fallback),
    without double-activating on the second click of a double-click.
  - Single click selects; second click on the already-selected row or the
    rendered action label/chip activates it (choose and document one clear
    mouse model; keep keyboard keys unchanged).
- Support selecting and activating a specific row action, not only action 0:
  - Preserve all row actions from the service payload in the host struct
    (op, label, and any open-file/focus/session/request_id/form_id/decision
    fields needed), and render/action-hint them deterministically so mouse
    hit-testing can identify the chosen action (for example inline action
    chips or an action strip on the selected row). Keep the display clean and
    low-noise; do not depend on or collide with active UI-clutter work.
  - Permission action clicks must send the same `code-permission` request as
    `y`/`a`/`n` (`once`/`always`/`reject`). Question `Skip`/answer clicks must
    use the existing `code-question`/question prompt paths; tool-error focus
    links must use the existing focus/attention path. Unknown/new action ops
    must no-op safely with a bounded log and no mutation.
  - If activating a non-primary action requires an additive `code-row` request
    field (for example `action_index`) or a new request op, implement it in
    `logic-go` (`view_ops.go`/`service.go`) with validation, update
    `PROTOCOL.md` as additive, keep older clients/requests compatible, and
    add Go compatibility tests. Existing `code-row` move/select/activate
    behavior and fixtures must remain valid.
- Pointer cursor should become the hand/pointer over clickable Code rows/action
  targets (and remain default/text where appropriate), mirroring
  `host_cursor_desired_kind` handling for Buffers/Options/execute. Pointer
  wheel scrolling, j/k scroll, `[`/`]`, Space, Enter, `y`/`a`/`n`, `q`, Esc,
  pane tab clicks, scrollbar drag, and focus requests must not regress.
- Keep row selection id-stable across live updates (`row_id` preserve/clamp)
  and preserve logs redaction/escaping: never expose raw row text/secrets
  beyond existing escaped `service_row` logs; no token leaks.
- Tests:
  - Headless Weston script cases using the existing M6 fixture rows (permission,
    question, diff/tool open-file, tool-error/focus) and `click-at` (add a
    deterministic probe/helper if needed for row/action geometry): click row
    selects by `row_id` and moves the highlight (PPM change); click/double-click
    activates open-file exact line; permission clicks send once/always/reject;
    question Skip sends cancel; focus action focuses target; header/blank/
    offscreen no-op; pane focus request and log `source=pointer`; keyboard
    regression coverage still passes.
  - Go tests for any additive request/action-index validation and fixture/API
    compatibility; run existing Code row check scripts.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh` and `test-keys.sh`).
- If logic-go changed: `cd logic-go && GOTOOLCHAIN=local
  GOPROXY=off CGO_ENABLED=0 go test ./...` plus `logic-go/test.sh`
  (or the Code-row/protocol checks it runs) passes.
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  real-seat/real-opencode limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-014"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-014-code-click "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
