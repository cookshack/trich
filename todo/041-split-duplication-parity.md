# 041 — Reconcile split-view duplication semantics and restore logic-go parity

Status: done — baseline repair `0cf3acbf5` plus split-targeting/check completion merged on main as `71f914d9f` (2026-12-22; logic-go 53-stage suite PASS)
Priority: p0
Area: logic-go layout/focus/tab/scroll/close/restore + slice C/Go edit parity
Verified against: main `931e152bc` (2026-12-22; initial review at `71b5ac494`)
Touches: `logic-go/{views.go,view_ops.go,restore.go,service.go,editkeys.go,core.go}`,
`slice/trich_slice.c`, logic-go checks under `logic-go/`
(`unified-check.mjs`, `restore-check.mjs`, `code-ux-check.mjs`,
`pane-close-check.mjs`, `scenario-expansion-check.mjs`, editkeys/core tests),
`logic-go/{test.sh,PROTOCOL.md,README.md}` only if semantics are
documented. No host-wayland source changes.
Conflicts: layout/restore/tab files overlap todo 034 (tabs per area) and any
other logic-go layout work — serialize or coordinate with 034/031; `slice/`
parity overlaps core edit cards. Do not edit `LEDGER.md`, `STATUS.md`, or
`DECISIONS.md`; report semantic decisions to the lead.

## Goal

Main `71b5ac494` fails `logic-go/test.sh` at stage 4 and in 6 stages total
because `e35a75f2d` changed split semantics (a split now keeps/duplicates the
view in the source pane instead of moving it) and changed dabbrev echo
clearing in Go without matching the C slice. Make the split-duplication model
coherent and deterministic across all service ops, restore, and tests, and
restore Go/C canonical parity. Do not hide or revert owner-requested behavior
blindly: decide and document the intended semantics, then make code and tests
agree.

## Current state (on main `71b5ac494`, reproduced by review)

- `logic-go/test.sh` exits 1 at stage 4:
  `dabbrev-complete: .trace differs from C baseline` (C trace 5604 bytes vs
  Go 5686 bytes). `editkeys.go` `completeCore()` now clears `core.Echo` when a
  completion succeeds (`if core.Echo != "" { echoSet(core, "", res) }`), but
  `slice/trich_slice.c` still emits the old echo behavior. The same mismatch
  fails `scenario-expansion-check.mjs`.
- `e35a75f2d` changed `views.go` `splitPane()` to stop removing the split view
  from the source pane when that pane had multiple tabs, and changed
  `view_ops.go` `handleFocus`/`handleTab` to prefer the active pane if it
  contains the view. The same view ID can now exist in two panes, but many
  operations still locate a view's pane with `paneContaining(viewID)` (first
  match) rather than resolving by the active/focused pane or an explicit pane:
  - `unified-check.mjs` FAIL: `view-scroll` on Code view returns `scroll.y=1`
    but `pane-1` (`active_tab=view-0`) keeps `scroll.y=0` — scroll landed in
    the duplicate pane.
  - `restore-check.mjs` FAIL: setup layout mismatch — pane-0 still has the
    duplicated Code view plus notes instead of the expected tab layout.
  - `code-ux-check.mjs` FAIL: `attention prev initial/last mismatch` —
    reported focus/pane does not match expected pane-1 (duplicate view
    resolution).
  - `pane-close-check.mjs` FAIL: `close active via view mismatch` — closing
    pane-2 by `view` returns focus `view-2`/`pane-2`-ish result instead of the
    surviving sibling's active tab because the view also exists in the
    sibling.
  - `077-m7-windowed.sh` and `088-man.sh` host failures may share this root
    cause; coordinate with todo 042's host test repair.
- Existing queue card 034 (`tabs per area`, `split duplicates current view`)
  overlaps this card. Either land this first (fixing current main red) and let
  034 build on it, or fold the mechanics into 034; do not create two
  conflicting split models.

## Requirements

- Make the intended split model explicit and consistent: define whether a
  split duplicates the active tab into both panes, what `active_tab` becomes
  in source/new panes, and how operations that take `view` resolve a pane when
  the same view ID appears in multiple panes (use focused/active pane, or add
  optional `pane` targeting; return a structured error rather than updating a
  random pane). Audit all pane/view operations in `view_ops.go`/`views.go`:
  focus, tab select/next/prev/close, history back/forward, view-scroll,
  pane close/max/resize, attention next/prev/focus, restore serialization,
  `paneContaining`, `activePaneState`, and window/listing publication.
- Add/update regression checks for duplicate-view operations: scroll/focus/tab/
  history/close/attention target the correct pane and surviving pane after
  collapse; restore round-trip preserves the duplicated layout and focus.
  Preserve canonical state/frame contracts; no view/buffer loss on pane close.
- Restore C/Go dabbrev parity: update `slice/trich_slice.c` (or both sides) so
  successful completion clearing stale echo is consistent, regenerate/verify
  canonical scenario trace only if the new behavior is intended and recorded;
  stage 4 and `scenario-expansion-check.mjs` must pass with no unexplained
  fixture drift.
- Keep `PROTOCOL.md`/README concision current if the view/pane targeting
  contract changes; no host-wayland source edits in this card.

## Acceptance

- `make -C logic-go test` / `./logic-go/test.sh` full
  suite PASS from a clean checkout (all stages, no temporary non-fatal copy).
- `unified-check.mjs`, `restore-check.mjs`, `code-ux-check.mjs`,
  `pane-close-check.mjs`, `scenario-expansion-check.mjs`, dabbrev/editor checks
  PASS; relevant checks repeated for determinism.
- C/Go scenario parity and contracts PASS; no `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md` edits.
- Report branch/hash, files changed, split/targeting semantic decision,
  commands/results, and any host tests still blocked on todo 042.

## Resolution (2026-12-22)

Main `0cf3acbf5` "fix post-split suite baseline regressions" already resolved
this card: split/open-file/focus/pane targeting resolves duplicated views
through `paneForView`/`paneShowingView`, dabbrev echo parity is restored in
`slice/trich_slice.c`, and the related logic-go checks were updated. Re-verified
on main `931e152bc`: `logic-go/test.sh` PASS all stages (53-stage
suite recorded at 031 merge `523ca3096`; 044 is bin/README-only). No remaining
work; card 043 no longer depends on 041.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-041"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-041-split-parity "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and semantic notes to the lead.
