# 042 — Repair host test regressions and m5 workflow after direct dogfood fixes

Status: done — merged `f14043233` (2026-12-22; full host 61-script suite + m5 check PASS; stale 030/m4/m5 expectations and m5 timeout fixed)
Priority: p0
Area: host-wayland feature tests / host behavior + m5 workflow gate
Verified against: main `931e152bc` (2026-12-22; initial review at `71b5ac494`)
Touches: `host-wayland/tests/{030-unified.sh,073-m7-commands.sh,077-m7-windowed.sh,088-man.sh,091-core-editor.sh,..}`,
`m4/combined-host.sh`, `m5/workflow-host.sh`,
host tests/README; host source under
`host-wayland/{host_prompts.c,host_input.c,host_special_views.c,host_render.c,host_commands.c}`
only where a real behavior bug is confirmed; coordinate logic-go fixes with
todo 041. No bench-only edits.
Conflicts: host tests/source serialize with all host-wayland cards (034-040,
030, 033, 038); m5 workflow references host command lists/pane overlays —
coordinate with 034/038. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make the host feature-script suite and m5 workflow gate green on main after
the `e35a75f2d` direct dogfood fixes. Three failures are stale expectations;
others may be real regressions from the split-duplication/focus/bury changes
and must be diagnosed before updating expectations. Also diagnose the
`m4-check --with-real` and `oracle` stages from the todo 028 `m5/check.mjs`
run; do not assume they are the same failures without evidence.

## Current state (reproduced on main `71b5ac494`)

Re-verified on main `523ca3096`/`931e152bc` (2026-12-22, after `0cf3acbf5`):
- `tests/073-m7-commands.sh`, `077-m7-windowed.sh`, `088-man.sh`, and
  `091-core-editor.sh` now PASS (`0cf3acbf5` repaired stale expectations).
  Do not redo these four.
- `tests/030-unified.sh` still FAILs: it expects `view-scroll` on `pane-0`,
  but focus selects `pane-1` which actively shows the duplicated Code view;
  actual log is `window_request ... op=view-scroll ... fields="pane":"pane-1","dy":1`.
  Update the expectation to pane-1 (or document different semantics if the
  split/focus model says otherwise).
- `m4/combined-host.sh` phase5 and `m5/workflow-host.sh` phase4 both FAIL
  `interactive same-pane replace open-file requests missing`: the
  Tab-completed existing file sends `"path":"parser.go","replace":true` while
  open-recent sends `"create":true,"replace":true`; both are same-pane replace
  requests. The editable surface command-overlay expectation in both phases is
  also stale: actual pane-related results are count=7
  (`pane close|pane max|pane next|pane next or split|bottom of pane|dir open
  other pane|top of pane`), not count=4.
- Keep the historical findings below for context; the remaining work is the
  above failures plus the full host/m5/m4 gate runs.

Historical findings from `71b5ac494`:

- `host-wayland/tests/run.sh --only 073-m7-commands.sh` FAIL:
  `execute_overlay ... needle="pane" count=7 ... results="pane close|pane max|pane next|pane next or split|bottom of pane|dir open other pane|top of pane"`
  but the test expects the old 5-item list/order (before top/bottom-of-pane
  commands). Update the expectation and PPM/selection assertions if needed.
- `077-m7-windowed.sh` FAIL: `multi-pane shared-window budget truncation
  missing` after the multi-pane script (`pane split`, `open-file`, `pane
  focus`, `tab select long1.txt`). Likely affected by the split-duplication
  change leaving different tabs/windows active; decide whether the test should
  be updated or windowed-budget behavior fixed. Keep window budget/truncation
  assertions meaningful (must actually exercise a truncated shared window).
- `088-man.sh` FAIL: `man local special q in one split pane leaves man visible
  in other pane missing` — after `q`/bury in one split pane, `man_status` is
  `active=0 ... lines=0` instead of the man view remaining visible in the
  other pane. Determine whether this is a real pane-local bury/focus bug or a
  stale test after split semantics changed; fix the behavior or update the
  test/PPM assertions without weakening pane-local bury/restore coverage.
- `091-core-editor.sh` FAIL: `editnav legacy Dir C-v cursor mismatch cursor=18
  page=17`. `e35a75f2d` changed new Dir selection to skip the synthetic parent
  row (`dir.go` sets `Cursor = dirParentOffset(...)`), so the page-down cursor
  no longer equals host `host_dir_page page`. Confirm intended Dir page goal
  behavior and fix the off-by-one or the host page log/test formula.
- `m5/workflow-host.sh` phase4 fails at the editable-surface command filter
  assertion (`count=4 ... results="pane close|pane max|pane next|dir open other
  pane"`), same stale expectation as 073 (current overlay has 7 pane-related
  results including top/bottom of pane and pane next or split). Update
  `m5/workflow-host.sh` line ~560 (and any sibling expectations).
- `m5/check.mjs` failed stages in todo 028 were only recorded by name:
  `logic-go-test`, `host-wayland-check`, `m4-check (--with-real)`, `oracle`
  (repeat 2), `m5-workflow`. `oracle` needs prepared `node_modules`/`lib` in
  linked worktrees (STATUS.md notes canonical passes 3/3 ×2), so verify it in
  a canonical/clean checkout before treating it as a main regression. Run and
  record exact failure excerpts for `m4-check --with-real` and `oracle`; fix
  real failures or document environment prerequisites in the card result.

## Requirements

- Diagnose each failure (stale expectation vs real behavior regression) before
  changing test assertions; keep coverage equivalent or stronger, especially
  pane-local man bury/restore, windowed budget truncation, Dir page navigation,
  and surface command filtering.
- `073`, `077`, `088`, `091` are already green on main `931e152bc`; fix the
  remaining stale expectations in `030-unified.sh`, `m4/combined-host.sh`, and
  `m5/workflow-host.sh`; update any host source only for confirmed real bugs
  (split/focus issues are already fixed by `0cf3acbf5`/031).
- Verify default `make -C host-wayland check` runs to completion
  (no early abort from a failing feature script) and passes all 60 feature
  scripts + top-level scripts; repeat affected scripts twice.
- Run `node m5/check.mjs` (or record exact stage outcomes with
  excerpts) in a checkout with required node_modules/oracle prerequisites;
  ensure `m5-workflow` passes and report `m4-check --with-real`/`oracle`
  results accurately (environment prerequisites called out separately from
  regressions).
- Keep token/secret non-leak and PPM/behavior assertions intact; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- `make -C host-wayland check` PASS in default mode on a clean
  build; `030-unified.sh`, `m4/combined-host.sh`, and `m5/workflow-host.sh`
  PASS twice (073/077/088/091 already pass on main `931e152bc`); no leftover
  weston/service/temp processes/dirs.
- `m5/workflow-host.sh` PASS (all phases), and `m5/check.mjs` stages pass or
  have documented environment-only failures with exact evidence.
- Report branch/hash, files changed, root cause for each remaining failure
  (030-unified, m4/m5 workflow), exact commands/results, m4/oracle findings,
  and any remaining dependency on todo 034/038 (041 is satisfied).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-042"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-042-host-tests "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual environment notes to the
  lead.
