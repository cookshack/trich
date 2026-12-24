# M6-T5 — Dir mark consistency + bulk marked operations

Status: done
Owner: agent

## Goal

Marks are preserved by watcher/restore but stale after rename/delete/copy, and
only `clear-marks` acts on them. Make marks consistent and add safe bulk actions
on marked entries.

## File ownership

Edit only `logic-go/dir.go`, new `logic-go/dir-bulk-check.mjs`, this card
(Evidence). Do not edit dir_watch.go/restore.go/host/m4/m5/test.sh/PROTOCOL/
ledger/status/readme; lead integrates and coordinates M5-T7.

## Interface

- Mark maintenance: rename remaps marks (path + descendant prefixes when
  renaming directories), delete prunes marks under deleted path, copy leaves
  source marks intact (or documented defined semantics); all workspace-relative,
  sorted, unique, confined; watcher/restore continue preserving valid marks.
- New edit-role `dir` actions with `base_seq` precondition, no mutation/seq on
  error, workspace confinement/symlink-parent rejection:
  * `delete-marks`: delete all marked paths; directories require
    `recursive:true` else `not_empty`/structured error; root/`.`/`..`/escape
    rejected; prevalidate all where practical; remove deleted paths from marks;
    refresh/select clamped; seq++ once success.
  * `copy-marks`: `to` required workspace-relative existing directory (or
    documented behavior); copy each marked entry into `to` with basename;
    directories require `recursive:true`; destination conflicts return
    `already_exists` without partial surprise (prevalidate); confinement
    enforced; refresh/keep marks defined; seq++ once success.
  * Empty marks/unknown action/invalid args -> structured error, no mutation.
- Host script/Dir command surface untouched by this card; lead/docs may wire later.

## Acceptance

New `logic-go/dir-bulk-check.mjs`: mark/rename/delete/copy stale-mark fixes,
descendant directory mark remap/prune; delete-marks/copy-marks success +
non-empty/conflict/escape/symlink/root/stale/read-only denials no mutation;
marks survive watcher/restore; canonical `.state`/`.frame` unchanged; token
non-leak. `node .../dir-bulk-check.mjs .../trich-service` PASS; `make -C
trich test` existing stages PASS. Report commit, commands,
results, limitations.

## Evidence

Implemented in `logic-go/dir.go`:
- Mark maintenance helpers (`sanitizeDirMarks`, `dirApplyMarkTransform`) keep
  marks workspace-relative, symlink-confined (via existing
  `validateDirChildPath` + `restoreConfinePath`), sorted and unique, and apply
  changes across all open listing views.
- `rename`: exact mark remaps to the new path; renaming a directory also remaps
  descendant marks (`from/...` -> `to/...`).
- `delete`: prunes exact and descendant marks under the deleted path.
- `copy` / `copy-marks`: source marks stay intact; copied destinations are not
  added to marks (deterministic non-additive copy semantics).
- `mark`: normalizes/dedupes/sorts/confines the mark list.
- `delete-marks` (edit role, `base_seq`): rejects empty marks (`invalid_request`),
  validates all workspace-relative marks, confines all targets, rejects
  root/escape/NUL/invalid paths, requires `recursive:true` for directories
  (`not_empty` for non-empty dirs, `invalid_request` for an empty dir without
  `recursive:true`), preflights permissions/writability and rejects stale/missing
  marked paths (`not_found`) before deleting anything; deletes all marked paths,
  prunes deleted paths from marks in all listing views, refreshes/clamps the
  view, and bumps `seq` once. Returns `target` (deleted paths joined) and `marks`.
- `copy-marks` (edit role, `base_seq`): `to` is a required workspace-relative
  existing directory (`.` is workspace root; missing -> `not_found`; file,
  symlink, escape or NUL/invalid -> `invalid_path`); copies each marked entry
  into `to` preserving basename, file bytes/mode and directory modes; directories
  require `recursive:true` (`invalid_request`); prevalidates all marks/sources/
  destinations/symlinks/duplicate basenames before copying so conflicts return
  `already_exists` with no partial mutation; rejects symlink entries/source trees
  and directory-into-itself; checks read permissions and destination writability;
  cleans up created copies on copy/refresh failure; refreshes the view, keeps
  source marks intact and bumps `seq` once. Returns `target` (`to`) and `marks`.
- `copyDirRecursive` now creates destination dirs writable (`0700`) while
  copying children, then applies the source dir mode, so read-only source dir
  modes copy correctly.
- `copy` also normalizes marks after success; `handleDirOp` adds `marks` to
  rename/delete/copy responses and lists the new actions in the unknown-action
  message.
- `dir_watch.go` / `restore.go` were not edited; valid marks continue to survive
  watcher refreshes and restore round-trips.

New `logic-go/dir-bulk-check.mjs` (stdlib Node, temp workspace and
runtime, accepts service binary arg) covers: mark/rename/delete/copy mark
maintenance including directory descendant remap/prune and cross-view remap;
non-additive copy marks; delete-marks/copy-marks success, bytes/modes, dir
recursive requirement, empty-marks/unknown/invalid args, missing/non-dir/escape/
symlink/NUL destinations, duplicate-basename and preexisting destination
conflicts with no partial copies, stale base_seq and stale-mark denials with no
mutation, non-empty and empty-dir denials with prevalidation, read-only role and
filesystem permission denials, watcher/restore mark survival (including
post-rename restore), canonical state/frame unchanged, and socket token +
secret-content non-leak/clean quit.

Verification (in worktree branch `agent/trich-m6t5`):
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
  -> build PASS
- `node logic-go/dir-bulk-check.mjs logic-go/.build/trich-service`
  -> PASS (4 sections: mark maintenance / bulk ops / watcher-restore / socket
  token non-leak, all M6-T5 Dir mark/bulk acceptance checks)
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  -> PASS, all 20 existing stages

Files changed: `logic-go/dir.go`,
`logic-go/dir-bulk-check.mjs`, this card (Evidence only).

Limitations / notes for the lead:
- `copy-marks` resolves `to` as workspace-relative (not relative to the current
  listing dir), per the card wording; `.` is workspace root.
- Copy operations do not mark copied destinations; source marks remain intact.
- `delete-marks` cannot roll back a filesystem recursion failure after
  prevalidation passes (Unix deletes cannot be undone); all practical
  path/source/destination/permission checks run before mutation.
- Watcher refreshes still preserve marks by design and do not prune marks made
  stale by external out-of-band renames/deletes because `dir_watch.go` is out of
  this card's file scope; explicit `dir` operations keep marks consistent.
- Filesystem permission denials rely on `syscall.Access` as the current user;
  the test's chmod denial blocks are skipped if run as root (`uid 0`).
- Card status/ledger/status docs left untouched for lead integration.
