# 111 — Restore startup resilience: skip/repair invalid restore entries instead of refusing to start

Status: done 2026-12-24 — merged `751437f74` (default staged transactional per-view salvage: stale absolute listing equal/inside active root normalized canonical relative, outside-root/../alias/control/symlink-unsafe skipped without reading/following; invalid listing history/marks/filter/sort/worktree/surface dropped/repaired; malformed editable/external/processes/markdown/output views/missing-unsafe buffer refs skip offending view preserving strict external row/duplicate session semantics; layout tabs/panes/history/active/focus/current/MRU/domain refs repaired with deterministic fallback view/tab, valid buffer editable view or fresh *scratch* fallback; valid unsaved text/marks/points preserved; all-or-nothing commit and canonical restore-save valid relative state; safe stderr/log `trich-slice: restore: salvaged views_skipped=... views_repaired=... layout_repairs=... ring_refs_dropped=... domain_refs_dropped=... reasons=... events=...` + additive restore_salvage/restore_skipped lifecycle no raw text/secrets/tokens/untrusted absolute paths; whole-file structural/security failures still fatal exit2 without mutation; explicit `--no-restore` launcher+service recovery starts fresh untouched restore with safe warning + launcher recovery hint; no auto quarantine default; synthetic restore-check twice PASS + E2E stale-listing+valid-editable/reload/--no-restore; Go tests + full logic 60/60 PASS serial 151.9s + bin/trich-check ALL PASS; lead gates restore-check x2 PASS, go test subset PASS, full logic 60/60 serial PASS (parallel runs hit pre-existing watcher/Dir timing flakes under concurrent worker load), trich-check ALL PASS; residual whole-file structural/security malformed JSON/schema/version/context/oversize/symlink/duplicate IDs/external row/layout errors remain fatal; owner runtime restore untouched; note merged over owner commits f93/335e)

## Goal

Make service startup resilient to restore-file drift/corruption from older
native builds or local runtime state: the daily `trich` launch must still
become ready and restore every valid buffer/view/layout/tab it can. A single
invalid listing/editable/external view (for example a stale absolute listing
path like `/home/matt/src/trich` that is now rejected by restore confinement)
must be repaired when safe or skipped/quarantined with a safe diagnostic, not
abort the entire restore load with exit 2 and leave the owner unable to start.
Never weaken restore path-confinement/security validation: invalid/escaping
paths are dropped, never accepted or followed.

## Current state (verified on main `1bd269c56`)

- Failure evidence: `servicelog` showed repeated
  `trich-slice: restore: Invalid restore listing path on view view-68`;
  `launcher` stopped with `service exited before ready (code=2)`. The restore
  file has valid views/buffers plus `view-68` as a `listing` view whose saved
  path is the absolute workspace path `/home/matt/src/trich`; current
  `normalizeRestoreListingPath`/`restoreListingPathConfined` explicitly reject
  absolute paths (and path-escaping aliases), and `applyRestoreBytes` returns
  on the first `case viewKindListing` validation error via
  `invalid restore listing path on view %s`.
- `loadRestoreIfExists` reads the entire restore JSON and calls
  `loadRestoreBytes` → staging `applyRestoreBytes`; any validation error is
  returned all-or-nothing, so the service exits code 2 in both `service.go`
  stdio startup and `socket.go` socket startup before publishing ready/creating
  the socket. There is no salvage, no per-view skip, and no `--no-restore`
  switch (only `--restore-file PATH`; launcher passes default
  `RUNTIME/restore.json`).
- Existing restore code already skips some views: `skippedBuffers` for
  binary/unsafe buffers, `skippedAliasViews`/`skippedViews` for ephemeral
  `@samples`/`@home`/invalid alias views, and layout/tab repair helpers; those
  paths must be reused rather than inventing a second restore model. Existing
  restore security tests (`restore_test.go` invalid restore matrix around
  lines 665-735) intentionally assert many malformed restore files are
  rejected without mutating live state; distinguish recoverable per-entry
  state from fatal file/schema/corruption cases and update intentional tests/
  docs accordingly.

## Requirements

- Per-view/entry salvage in staged restore load (default; no owner flag
  required): for a recoverable invalid view/entry, skip/quarantine the invalid
  view/entry and continue restoring valid state instead of aborting startup.
  At minimum handle the observed case: `viewKindListing` with an absolute
  listing path that is the workspace root/equivalent inside the active root
  → normalize to `.` when safe, or skip/quarantine the view when it is
  outside roots/aliases/traversal/symlink-unsafe (never read/open outside
  work root or active profile roots). Also define bounded salvage behavior for
  invalid listing history/marks/filter/sort/worktree/surface fields (drop
  invalid entries or use defaults where safe), missing/unsafe buffer refs,
  malformed editable/external/processes/markdown views, invalid layout refs
  and stale view IDs, and invalid domain refs — either skip the offending
  view/entry or repair to a safe default consistent with existing restore
  invariants. Keep unsaved valid editable buffer text/content, marks, points,
  valid views/rings, and restore-save round-trip intact.
- Layout/identity repair: after skipping or dropping a view, repair area tabs,
  per-tab layouts/panes/focus/current buffer/ring/domain refs so no dangling
  `view-*`/tab/pane IDs remain; preserve valid tabs/panes and the focused
  view/buffer where possible. If the entire layout becomes empty or a tab/
  pane needs a fallback, create a valid minimal/default view or tab using
  existing restore service conventions; never publish a half-applied restore.
  Keep `loadRestoreBytes` transactional (staging service; commit only after
  complete salvage/validation) and ensure malformed/too-large/unsupported
  schema/JSON/top-level fields cannot mutate or crash a live service.
- Diagnostics/startup: log/publish safe additive salvage diagnostics (counts,
  reason codes, view kind/id where safe, skipped/repair decisions; never raw
  buffer text, secrets/capability tokens, or unescaped absolute paths) through
  service stderr/logs/ready status the owner can find via `trich logs`/
  service log. Startup should succeed when salvage resolves all per-view
  issues. If the whole restore file is unreadable/structurally invalid (bad
  JSON, unsupported schema/version, oversized, symlink/non-regular), do not
  permanently block launch: either move/quarantine the bad file aside and
  start fresh with a safe warning, or provide a documented explicit
  `--no-restore`/equivalent recovery path that starts fresh without touching
  the original file; add a launcher error/hint if a fatal restore path still
  exits, so the owner is told how to recover. Decide the preferred
  default/flag behavior in the card implementation and document it in
  `logic-go/PROTOCOL.md`/README and `bin/README.md` as affected.
- Security/non-leak: keep restore path confinement and profile-root/workspace
  checks strict; invalid/escaping absolute or `..`/symlink paths are never
  followed or accepted, only skipped/repaired within roots. Do not write the
  quarantined runtime state back with invalid content unexpectedly; a later
  restore save after salvage should produce a valid canonical restore file.
  Preserve no-secret/no-token/no-raw-path checks in logs and do not add user
  runtime restore data to repo fixtures.
- Tests: add/extend Go unit tests in `restore_test.go` (and restore check
  script/stage) for: owner-equivalent stale absolute listing path inside work
  root repairs/skips and service start succeeds; invalid listing path outside
  root/alias/symlink path is skipped/quarantined without reading outside;
  skipped view is removed from ring/layout/area tabs/pane focus with valid
  fallback and valid buffers/text retained; invalid history/marks/filter/sort/
  worktree/surface cases; multiple bad views + good views salvage; malformed
  top-level JSON/schema/oversize behavior and recovery flag/fresh-start path;
  subsequent restore save is valid and loads cleanly; safe diagnostics no
  path/token/text leak. Update `restore_test.go` invalid-matrix expectations
  intentionally where salvage changes recoverable cases; keep security-denial
  cases strict. Add focused startup/E2E evidence reproducing a synthetic
  restore with one invalid listing view + valid editable content, then
  `loadRestoreIfExists`/socket ready succeeds and `trich` starts (no
  `service exited before ready`).
- Documentation: update `logic-go/README.md`/`PROTOCOL.md` restore schema/
  salvage/error behavior and `bin/README.md` recovery flag/hint if added;
  no host-wayland README changes unless host UI/status is touched. Do not
  edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Acceptance

- Focused restore tests/`restore-check.mjs` pass twice; `go test ./...` and
  `make -C logic-go test`/full logic-go suite pass; host check only
  if host files are touched.
- Reproduce with a synthetic restore fixture containing a stale absolute
  listing path like the owner's `view-68` plus valid editable buffers/views:
  service becomes ready and host attaches with valid content restored, bad view
  absent/repaired, safe salvage diagnostic present, no exit code 2, no path/
  token/secret leak; verify full restore save reloads cleanly.
- Report branch, commit, exact tests/log evidence, chosen default vs recovery
  flag behavior, residual risks (which malformed restore cases remain fatal),
  and confirm `out/session/restore.json` was not modified/committed
  as part of the fix.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-111"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-111-restore-salvage "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Use synthetic fixtures; do not copy owner
  runtime restore files.
- Commit one native-only commit; report branch, hash, tests/results, logs,
  residual limitations, and the owner recovery command if applicable.
