# M6-T18 — Dir watcher keeps marks consistent on out-of-band rename/delete

Status: done
Owner: agent

## Goal

M6-T5 made explicit Dir rename/delete/copy/mark ops remap/prune marks across
views, but watcher refreshes preserve marks verbatim, so marks can point at
paths that vanished due to out-of-band filesystem renames/deletes. Close that
gap while keeping marks stable across unrelated watcher ticks and preserving
M5-T7/M6-T8 confinement/scope/coalescing.

## Requirements

- On watcher refresh (pane-attached listings only, per M6-T8), prune marks that
  no longer exist (exact or descendant-prefixed paths) and normalize remaining
  marks workspace-relative/sorted/unique; do not invent/remap marks on
  out-of-band rename (rename is seen as delete+create, stale mark pruned; document
  deterministic policy).
- Preserve valid marks across normal ticks and unrelated changes; preserve
  valid marks through restore; no mutation/seq bump when nothing changed; one
  coalesced update per changed tick as before; marks in all open/closed listings
  stay normalized; selection/cursor preserved/clamped deterministically.
- Keep `dir_watch.go` scope (pane-attached listings only, interval 0 disabled,
  Lstat non-following scans, symlink confinement from M5-T7/M6-T13, clean
  shutdown/token non-leak).
- New deterministic `logic-go/dir-watch-marks-check.mjs` (stdlib Node, service
  binary arg, temp workspace/runtime): mark file/dir, out-of-band delete/rename
  prunes stale marks incl descendant marks on watcher tick, unrelated change
  preserves marks, no redundant seq bump, closed view not watched/updated but
  marks normalized on reopen, restore keeps valid marks, selection/clamp, socket
  token non-leak/clean quit.

## File ownership

Edit only `logic-go/dir_watch.go` (and minimal mark helper in
`dir.go` only if strictly needed and reported), new
`logic-go/dir-watch-marks-check.mjs`, this card. Do not edit
core/view_ops/restore/opencode*/host/m4/m5/test.sh/PROTOCOL/ledger/status/
readme; lead integrates.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; existing `dir-check.mjs`, `dir-watch-scope-check.mjs`,
`dir-bulk-check.mjs`, `hardening-check.mjs`, full `make -C logic-go
test` (all existing stages) PASS. Report branch/commits, commands/results,
policy, limitations.

## Evidence

- Branch: `agent/trich-m6t18` (worktree
  `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m6t18`).
- Implementation commit: `6c1ae5e43a63daa00434926eae016de651288680`
  (`trich: M6-T18 prune stale Dir watcher marks on refresh`).
- Policy and implementation:
  - Watcher mark maintenance lives in `logic-go/dir_watch.go`. On each tick,
    only pane-attached listings are scanned (M6-T8 unchanged); for each attached
    listing the watcher prunes marks whose workspace-relative path cannot be
    Lstat-confirmed to exist inside the workspace. `dirMarkExists` normalizes
    with `validateDirChildPath`, rejects symlink escapes with
    `restoreConfinePath`, and uses `os.Lstat` (final component never followed),
    so missing exact paths, missing ancestors of descendant marks
    (`dir/child`), unreadable paths, and escaping symlink marks are pruned.
    Remaining marks are passed through `sanitizeDirMarks` and stay
    workspace-relative, confined, sorted and unique.
  - Deterministic non-remap policy: watcher pruning is path-existence based. An
    out-of-band rename is observed as delete+create, so the stale old-path mark
    is pruned and the new path is never auto-marked. Explicit `dir rename` keeps
    its M6-T5 remap behavior.
  - On a changed listing signature `refreshDirFromWatch` refreshes entries,
    prunes marks, bumps revision once and preserves/re-selects the selected path
    or clamps the cursor. On an unchanged-signature tick, attached listings only
    have marks pruned/normalized if they actually changed; revision increments
    only then. Any attached-listing change still produces one coalesced
    snapshot/seq bump per tick (`changed` aggregate in `scanDirWatcher`); quiet
    ticks mutate nothing and bump nothing.
  - Closed views remain unwatched, uncounted and untouched while detached. On
    reopen `handleOpenDir` in `logic-go/dir.go` (minimal +5-line mark call, as
    allowed by the card) runs the same prune/normalize helper immediately, and
    a detached restored/reopened view with a stale signature also normalizes
    marks on its baseline tick. This required no mark helper in `dir.go`.
  - Interval 0 still disables scanning/status completely. `computeDirWatchSig`
    Lstat/WalkDir non-following scans and `dirConfine` symlink confinement are
    unchanged. Restore validation/mark loading is untouched, so valid restored
    marks remain.
- New `logic-go/dir-watch-marks-check.mjs` (stdlib Node, binary arg, temp
  workspace/runtime) covers: stdio mark file/dir + descendant marks, exact file
  delete prune, recursive dir delete exact+descendant prune, out-of-band rename
  non-remap prune, unrelated change preserving valid marks/selection, quiet
  tick no seq/event/mutation, selection removal deterministic clamp, closed view
  unwatched/unupdated and marks normalized on reopen with catch-up watch event,
  restore preserving valid marks then watcher pruning a stale one, interval 0
  disabled quiet + explicit refresh, and socket watcher prune + token/secret
  non-leak + clean quit/cleanup.
- Commands (all in worktree, all PASS):
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> build PASS.
  - `node --check logic-go/dir-watch-marks-check.mjs` -> PASS.
  - `node logic-go/dir-watch-marks-check.mjs logic-go/.build/trich-service`
    -> `dir-watch-marks-check: PASS all M6-T18 Dir watcher stale-marks checks`
    (all 5 sections).
  - `node logic-go/dir-check.mjs logic-go/.build/trich-service`
    -> `dir-check: PASS all M5-T1 ... checks`.
  - `node logic-go/dir-watch-scope-check.mjs logic-go/.build/trich-service`
    -> `dir-watch-scope-check: PASS all M6-T8 ... checks`.
  - `node logic-go/dir-bulk-check.mjs logic-go/.build/trich-service`
    -> `dir-bulk-check: PASS all M6-T5 ... checks`.
  - `node logic-go/hardening-check.mjs logic-go/.build/trich-service`
    -> `hardening-check: PASS all M5-T7 ... checks`.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 28 existing stages.
- Files changed (implementation commit): `logic-go/dir_watch.go`,
  minimal reopen normalization call in `logic-go/dir.go`, new
  `logic-go/dir-watch-marks-check.mjs`, plus this card's Evidence.
- Limitations / notes for the lead:
  - New `dir-watch-marks-check.mjs` is not wired into `test.sh` (out of file
    scope; lead integrates).
  - Watcher mark pruning is per pane-attached listing tick; closed listings are
    deliberately not normalized while detached and normalize immediately on
    reopen.
  - Lstat errors other than a successful existence check (including permission
    errors) prune the mark deterministically; escaping symlink marks are pruned
    without following or leaking outside targets.
  - Out-of-band renames never invent remapped marks; explicit `dir rename` ops
    remain the only remapping path per M6-T5.
  - Card `Status`/`Owner`, ledger, status, decisions and READMEs left untouched
    for lead integration.
