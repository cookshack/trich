# 054 — Repair stale shell/compile host test and wire unrun shell/runline tests into the runner

Status: done: merged `0b4689b26` (focused 126–128 PASS; full host check hit pre-existing `118-input-pipeline.sh` flake while 043/045 load tests ran; wrappers use 126–128)
Priority: p2
Area: host-wayland regression tests / shell+compile coverage
Verified against: main `931e152bc` (2026-12-22)
Touches: `host-wayland/test-shell-compile.sh`,
`host-wayland/test-shell-errors.sh`,
`host-wayland/test-runline.sh` (only if a real expectation defect
is found), and new thin feature scripts under
`host-wayland/tests/` (e.g. `123-shell-compile.sh`,
`124-shell-runline.sh`, `125-shell-errors.sh`). No host production source,
Makefile, or README edits unless a confirmed behavior bug/coordination with the
host track requires it.
Conflicts: host source and shared test infrastructure serialize with all host
cards (034-040, 042, 045, 047, 048). Keep this card to its own top-level
scripts and new uniquely named runner wrappers; do not edit files touched by
042 (`073/077/088/091`), 048, or existing `tests/080`/`078`/`lib.sh`/`run.sh`.
Preserve canonical contracts and the C host + Go logic-service split. Do not
edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Two problems hide shell/compile/run-line host regressions: one existing
top-level host test is stale and fails, and several top-level host test scripts
are not wired into the headless runner/`make check` at all. Repair the stale
assertion without weakening read-only protection, and make these tests part of
the normal host check so future regressions are caught.

## Current state (verified on main `931e152bc`)

- `./host-wayland/test-shell-compile.sh` fails at step 23:
  expected `response_ok=0 response_code=read_only_view active_kind=output` for
  `text Z` typing while the compile output view is focused; actual line is
  `info script_step index=23 command=text Z seq=16 focus=view-2 active_pane=pane-0 panes=1 views=3 response_ok=1 response_code= active_kind=output active_title="Compile: printf compile-ok; exit 0" ...`.
  The host now blocks text on non-editable focused views locally in
  `host_apply_text_input()` (`!host_entry_is_editable(e)` ->
  `host_key_empty(h, label, "text")`, returning 1), so no service `apply` is
  sent and `seq` stays 16; the output view/file remain unchanged. The test
  assertion predates this host-side guard and expects the old service
  `read_only_view` response.
- `host-wayland/test-shell-errors.sh` (legacy+windowed diagnostic
  navigation) and `test-runline.sh` (run-this-line/code/region) both PASS when
  run directly today, but neither is invoked by `test-headless.sh`, the
  `tests/run.sh` feature runner, or `Makefile check` (only README prose
  mentions them). `test-shell-compile.sh` is likewise not run by `make check`;
  `test-buffer-keys.sh` and `test-syntax-host.sh` are already wired via
  `tests/080-m8-feedback-close.sh` and `tests/078-m7-tree-sitter.sh`.
- Note existing duplicate test-number prefix `103-code-config.sh` /
  `103-newline-indent.sh`; choose non-colliding new runner numbers.

## Requirements

- Update the stale step-23 assertion in `test-shell-compile.sh` to assert the
  real current contract: typing at the focused output view is rejected with a
  bounded `host_key_empty` log (`source=text`), no service mutation/`seq` bump
  (compare step-22 vs step-23 `seq`), output view stays active/read-only, no
  buffer/file/output text changes, status line remains clean; keep the rest of
  the script's assertions intact. Do not drop read-only coverage or weaken PPM/
  token checks; if investigation shows a real regression rather than a stale
  expectation, stop and coordinate with the host track instead of masking it.
- Add thin runner feature scripts under `tests/` that invoke the three
  top-level scripts (follow the existing `tests/080` pattern for invoking a
  top-level `test-*.sh`, but avoid changing shared `lib.sh`/`run.sh`; each
  wrapper must run standalone under the runner's timeout and cleanup and leave
  no Weston/service/temp processes or dirs). Use fresh numbers above 122
  (`123`-`125`) and mark `# serial: 1` if needed to avoid nested Weston load;
  verify `tests/run.sh --list` includes them and `make check` runs them via the
  auto-discovered runner.
- Run fixed `test-shell-compile.sh` twice directly; run
  `tests/run.sh --only 123,124,125` twice; run one full
  `make -C host-wayland check` once (report runner timing/JSON) or
  exact remaining unrelated failures. Keep assertions deterministic with no
  tight wall-clock gates.
- No host production code changes unless a real bug is proven and serialized
  with the host track; no README/Makefile edits required for runner
  auto-discovery (README may be updated only if conflicts are clear).

## Acceptance

- `test-shell-compile.sh`, `test-shell-errors.sh`, `test-runline.sh` PASS;
  new runner wrappers appear in `tests/run.sh --list` and pass twice under the
  runner with no leftover processes/temp dirs.
- Full `make -C host-wayland check` PASS once or remaining
  failures recorded with evidence; PPM/token-non-leak assertions intact.
- Report branch, commit hash, files changed, exact commands/results, and
  residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-052"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-052-shell-tests "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual risks to the lead.
