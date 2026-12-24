# M6-T8 — Dir watcher: stop scanning closed/hidden Dir views; scope status/tests

Status: done
Owner: agent

## Goal

`scanDirWatcher`/`dirWatchStatus` iterate every listing in `vm.views`; closing
a tab leaves the view in `vm.views`, so closed Dir views stay hashed every tick
and counted as watched. Scope watching to pane-attached listings and re-arm on
reopen/reveal.

## File ownership

Edit only `logic-go/dir_watch.go` (plus view_ops.go only if needed for
attach/detach helper), new `logic-go/dir-watch-scope-check.mjs`, this card. Do
not edit dir.go/host/m4/m5/test.sh/PROTOCOL/ledger/status/readme; coordinate
with M5-T7 watcher soak tests.

## Requirements

- Watcher scans only open/pane-attached Dir views (count status `watched` accordingly); closed tabs not scanned/updated/counted; re-open/reveal/split/restore
  re-establishes watching; watcher never leaks outside work; rapid changes in
  open nested dir still one coalesced seq bump per changed tick; disabled 0;
  clean shutdown; existing dir-check watcher tests keep passing.

## Acceptance

New `logic-go/dir-watch-scope-check.mjs` (service binary arg): close Dir tab ->
no updates/status count decreases; external create in closed dir ignored; reopen/
reveal -> watched/resumes; rapid nested burst coalesces; status matches live
views; `dir-check.mjs` PASS; `make -C logic-go test` all stages PASS.
Report commit, commands/results, limitations.

## Evidence

- Branch: `agent/trich-m6t8` (worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m6t8`).
- Implementation: `logic-go/dir_watch.go` adds `dirWatchAttached` (listing kind,
  non-nil Dir, `vm.paneContaining(rec.ID) != nil`) and uses it in
  `initDirWatchSignatures`, `scanDirWatcher`, and `dirWatchStatus`. Closed-tab
  listings remain in `vm.views`/`vm.byDirPath` for reopen but are not hashed,
  refreshed, or counted; reopen/reveal/split/restore automatically re-arm via
  dynamic pane attachment. No changes to `view_ops.go`, `dir.go`, `restore.go`,
  `service.go`, `socket.go`, `test.sh`, protocol docs, ledger/status, or READMEs.
- New `logic-go/dir-watch-scope-check.mjs` (stdlib Node, temp workspace/runtime,
  binary arg) covers: stdio close tab -> silent/ignore closed-dir create/count
  decreases; reopen catch-up watch event; nested parent+sub dir rapid burst one
  coalesced seq bump; marks/selection preserved; reveal re-arms new path; split
  keeps one watched view and closing one pane tab leaves it watched; closing
  last pane tab -> watched 0 and further changes ignored; interval 0 quiet +
  explicit refresh; socket scope/status/token+secret non-leak/SIGTERM cleanup;
  stdio clean quit exit 0.
- Commands (all PASS):
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
  - `node logic-go/dir-watch-scope-check.mjs logic-go/.build/trich-service`
    -> `dir-watch-scope-check: PASS all M6-T8 Dir watcher scope checks`
  - `node logic-go/dir-check.mjs logic-go/.build/trich-service`
    -> `dir-check: PASS all M5-T1 Dir watcher/file-ops/acceptance checks`
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> all 24 stages PASS (including M5-T7 hardening/soak watcher stages).
- Limitations: new check script is not wired into `test.sh` (file ownership
  excludes `test.sh`; lead integrates). Reopening a closed Dir view whose disk
  contents changed while closed emits one coalesced catch-up `dir-watch` update
  on the first tick after reattach (stale signature persists while detached).
  Restored closed Dir views keep `watchSig==""` until attached; first scan after
  reattach baselines silently then watches subsequent changes. No explicit
  restore of a closed-only Dir view scenario in the new check (restore coverage
  remains in `dir-check` and `dir-bulk-check`).
