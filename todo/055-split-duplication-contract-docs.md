# 055 — Document split-duplication/pane-view targeting contract and close duplicate-view test gaps

Status: done — merged `12a83212f` (2026-12-22; split/duplicate-view contract documented; new stage-54 duplicate-view matrix + full 54-stage logic-go suite PASS)
Priority: p2
Area: logic-go layout/pane semantics / PROTOCOL docs / regression checks
Verified against: main `b83ecbc3c` (2026-12-22, includes 041 resolution `0cf3acbf5`)
Touches: `logic-go/{PROTOCOL.md,README.md}` and logic-go checks
(`pane-close-check.mjs`, `unified-check.mjs`, `restore-check.mjs`,
`code-ux-check.mjs`, new small duplicate-view check/test if needed);
production logic-go source only if a new regression exposes a confirmed bug.
No host-wayland source changes.
Conflicts: logic-go docs/check files serialize with logic-go cards
032/041/048/049 and any active logic-go worker; keep existing check assertions
equivalent or stronger. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Finish the todo 041 acceptance requirement to keep `PROTOCOL.md`/`README.md`
current when the view/pane targeting contract changes, and close any remaining
duplicate-view regression coverage gaps.

## Current state (found reviewing 041 on `b83ecbc3c`)

- `0cf3acbf5` resolved the split/focus/pane targeting regressions:
  `views.go` added `paneForView` (active pane wins if it contains the view,
  else first containing pane) and `paneShowingView` (active pane showing the
  view as active tab, else any pane actively showing it, else `paneForView`),
  and `view_ops.go`/`attention.go` use them for focus, tab, pane lifecycle,
  bury, view-scroll, code-row, code-session attach, attention, etc.
  `openFileInternal(..., "split")` removes a newly opened document's extra
  source-pane tab so the split opens it only in the new pane while keeping the
  source pane's active tab; `pane split` still duplicates the current view into
  the new pane. Dabbrev echo clearing is restored in `slice/trich_slice.c`.
- Focused checks `unified-check`, `restore-check`, `code-ux-check`,
  `pane-close-check`, and `scenario-expansion-check` PASS on current main.
- However `PROTOCOL.md` still documents `open-file` split as only "creates a
  new focused pane", `pane split`/`focus`/`tab`/`view-scroll` without saying
  that split duplicates the current view/tab or how an operation taking a
  `view` resolves a pane when the same view ID appears in multiple panes
  (active-pane containment vs active-tab showing preference), and README does
  not summarize the model. The behavior is currently documented only in code
  comments.
- Regression coverage for duplicate-view operations was updated in existing
  checks (`pane-close-check` close/active-tab behavior, `restore-check` focus
  round-trip, `unified-check` scroll, `code-ux-check` attention), but there is
  no single focused duplicate-view matrix clearly covering `focus`, `tab
  select/close`, `history` back/forward, `view-scroll`, `pane close`/`max`,
  `attention`, and restore with the same view ID in two panes.

## Requirements

- Document the intended split-duplication and view/pane targeting contract in
  `logic-go/PROTOCOL.md` (and a concise summary in `README.md`):
  what `pane action:"split"` and `open-file`/`open-dir` `open_in:"split"`
  duplicate vs place, resulting pane tabs/active tab/focus, and the resolution
  rule for ops targeting a `view` when it appears in multiple panes (including
  explicit `pane` taking precedence where supported, focus/attention
  active-tab preference, other ops active-pane-containment fallback, and
  `view-scroll`/`tab`/`history`/`pane close` behavior). Keep docs concise and
  consistent with the code/comments and any additive 034 layout work noted.
- Add or consolidate a focused duplicate-view regression check (in an existing
  check or a small new script wired into `test.sh` only if worthwhile) that
  uses split-duplicated views in two panes and asserts the correct pane is
  targeted for: focus, tab select/next/prev/close, history back/forward,
  view-scroll, pane close/max collapse focus, attention focus, and restore
  round-trip preserving duplicated layout/tabs/focus; assert no view/buffer
  loss on pane close and no wrong-pane mutation. If a test reveals a real
  behavior bug, fix it narrowly and report the semantic decision.
- Do not change canonical `.state`/`.frame`/legacy v1 contracts or weaken
  existing checks/host behavior; keep token/path non-leak.

## Acceptance

- `PROTOCOL.md`/`README.md` clearly document the split duplication and
  duplicate-view pane resolution contract and match actual behavior.
- New/updated duplicate-view checks PASS twice; `make -C logic-go
  test` / `./logic-go/test.sh` ALL PASS (report stage count),
  including `unified-check`, `restore-check`, `code-ux-check`,
  `pane-close-check`, `scenario-expansion-check`, and canonical/legacy parity.
- Report branch/hash, files changed, any semantic clarification/bug found,
  exact commands/results, residual risks; no `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-055"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-055-split-contract "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/semantic notes, and residual risks to the lead.
