# 049 — Todo 031 before/after responsiveness evidence, coverage gaps, and large-`@home` async path

Status: done: merged `54dfb5ca3` (`@home` async path + per-action/deep-soak/stream checks + `RESPONSIVENESS.md`; `go test ./...` PASS, service-responsive-check PASS, 54-stage logic-go PASS)
Priority: p2
Area: logic-go service responsiveness / Dir async / watcher soak / benchmark evidence
Verified against: main `d8e4f75c8` (2026-12-22, includes merged todo 031)
Touches: `logic-go/{dir_async.go,dir.go,dir_place.go,home.go,service.go,dir_async_test.go,service-responsive-check.mjs,dir-latency-check.mjs,PROTOCOL.md,README.md}`,
plus a committed compact measurement section/artifact under
`logic-go/` (e.g. `RESPONSIVENESS.md` or additive JSON result
files); no host-wayland source changes.
Conflicts: logic-go Dir/async/service/home/check files serialize with logic-go
cards 032/041/048 (and any active logic-go worker); benchmark docs/results
coordinate additively with 043/046/033. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Close the acceptance and review gaps left by todo 031 (`6a523329d`):

1. Todo 031's acceptance asked for a before/after metrics table and report
   covering large-Dir open/up/back/refresh and move/select p50/max, concurrent
   typing/stream loop stalls, watcher scans/CPU/RSS over a soak on a large/deep
   tree, long-transcript burst CPU/RSS/publish counts and payload, and
   large-file open timing. The merged tree only adds
   `service-responsive-check.mjs --bench` and a few CPU fields in
   `snapshot-hotpath-check.mjs`; there are no committed before/after numbers or
   reproducible baseline comparison for 031, and the new check reports only an
   aggregate `nav_p50_ms`/`nav_max_ms` rather than per-action timings.
2. The focused check's watcher soak runs on a flat 4.5k-file root, not a
   large/deep tree, and its stream result omits service CPU, publish count and
   payload bytes; its PASS banner also claims "parity" without asserting
   canonical v0/legacy v1 parity in that script (the main suite covers parity
   separately).
3. Large `@home` Dir listings still bypass the async path entirely:
   `dirReadEntriesBudgetCancel` returns `complete=true` for `@home`,
   `deferDirRefresh`/`deferDirSetVisibility` special-case `@home` to a
   synchronous `dirRefresh`, and `goto-home`/`open-dir @home` read the whole
   HOME directory synchronously in `openHomeAliasDir`/`buildHomeAliasRecAt`.
   A large HOME therefore still blocks the serialized service loop on
   `goto-home`, `open-dir @home`, `dir refresh`/reveal/visibility, contrary to
   the large-Dir responsiveness goal (while keeping the fixed `@home` alias and
   no absolute-path leakage).

## Current state (do not redo)

- Todo 031 (`6a523329d`, docs `523ca3096`) added async large-listing reads with
  one worker and a 64-request arrival queue for `open-dir`/`dir`/
  `close-buffer`/`restore-save`, `dir_async` lifecycle status, watcher async
  refreshes + adaptive/idle backoff + quick top-level polls, additive watcher/
  file-watcher stats, `fstatatNoFollow`, `service-responsive-check.mjs`, and
  tests/docs. Do not rewrite that architecture or change established queue/
  response/seq semantics.
- Todo 031's merged checks PASS (`53/53` logic-go suite reported) and focused
  `service-responsive-check.mjs --bench` currently reports roughly: large open
  ~94 ms, aggregate nav p50 ~231 ms / max ~328 ms, typing p50 ~4.5 ms / max
  ~28 ms, soak 3 s with 2 full scans / ~7.7% CPU / ~22 MiB RSS, large-file open
  ~13 ms. These are single uncommitted samples, not a before/after comparison.
- Existing `dir-latency-check.mjs`, `large-file-check.mjs`,
  `windowed-view-check.mjs --stress`, and `snapshot-hotpath-check.mjs --bench`
  already cover large-tree navigation, large-file, windowed snapshot, and
  long-transcript burst metrics; reuse/extend them rather than duplicating
  large harnesses.

## Requirements

- **Commit reproducible before/after measurements:** measure a pre-031
  logic-go baseline (e.g. a worktree at `d61bf5528`/`a75084445` before the
  031 code commits) and current `main` with the same probes on the same
  machine/filesystem/load, and record a compact path/secret-free before/after
  table plus exact commands, commits/build flags, host/load context, and sample
  counts in a committed doc/artifact (do not leave numbers only in chat). Cover:
  - large-Dir per-action `open`/`up`/`back`/`refresh`/`move`/`select` request
    latency p50/max and service-loop stall during concurrent typing + live Code
    stream;
  - watcher full/quick scan counts/durations, CPU, RSS, and publish count over
    an idle no-change soak on both a large flat root and a large/deep tree
    (e.g. the existing 40x10x100-style tree), with no churn asserted;
  - long-transcript stream/burst service CPU, RSS, publish count, and payload
    bytes (extend `snapshot-hotpath-check.mjs --bench` or the focused check
    output, and report before/after);
  - large-file open/window timing and loop stall.
  Make the comparison reproducible with a documented command (a small
  baseline-compatible probe/flag is fine; baseline binary lacks 031-only
  lifecycle fields, so do not require those fields when measuring the
  baseline).
- **Close focused check coverage gaps:** update `service-responsive-check.mjs`
  (and/or `dir-latency-check.mjs`) to report and bound per-action Dir latencies
  rather than only one aggregate; add a deep-tree idle watcher soak assertion
  (scans/CPU/RSS/no events) alongside the flat-root soak; include stream CPU/
  publish/payload metrics in the machine-readable result; and either assert
  canonical v0/legacy v1 byte parity in the script or correct the misleading
  PASS text, keeping the dedicated suite parity checks. Keep the checks
  deterministic, reasonably fast, and repeatable twice on main.
- **Make large `@home` Dir reads nonblocking:** route large `@home` listing
  reads through the bounded probe/async worker path (and use it from
  `goto-home`/`open-dir @home`/`dir refresh`/reveal/visibility), or, if a full
  async home path is not practical, enforce a documented strict cap and prove
  the loop stays responsive. Preserve `@home` confinement/alias validation,
  fixed alias paths/titles (never echo the absolute home path or tokens),
  restore exclusion, selection/marks/history semantics, worker cancellation/
  join, and queue ordering. Add a focused test with a large temporary HOME
  proving typing/lifecycle requests stay responsive while an `@home` open or
  refresh is pending and that final listing/path non-leak holds.
- Update `PROTOCOL.md`/`README.md` if additive fields/behavior change; keep
  canonical `.state`/`.frame`/legacy v1 payload compatibility and no token/path
  leak.

## Acceptance

- Committed before/after metrics table/artifact with exact reproducible
  commands and commits, covering every category listed above (including
  per-action large-Dir timings and deep-tree watcher soak), with host/load
  context and honest residual limits.
- Expanded focused checks PASS twice; `PATH=/home/matt/tools/m2/go/bin:$PATH
  make -C logic-go test` ALL PASS (report stage count), including
  canonical/legacy parity and no secret/path leak.
- Large-`@home` test proves responsive nonzero-typing/status under pending
  open/refresh, final listing correctness, alias confinement/path non-leak, and
  clean worker shutdown; existing home/goto tests still PASS.
- Report branch/hash, files changed, protocol notes (if any), measurements,
  residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-049"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-049-responsive-evidence "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, and any protocol note to the lead.
