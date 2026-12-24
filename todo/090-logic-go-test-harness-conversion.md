# 090 — Logic-go test harness conversion: in-process/shared-service tests and parallel Go suites

Status: done: merged `c93f26085` (rebased onto main; 5 commits ae1b05b65..82359c3af; default `--jobs 6` full 54/54 in 19.7s/24.3s rebased gate, fast 26/26 7.4s, jobs8 20.7s; TEST-COVERAGE matrix, query-replace/save Go conversion, 156 tests parallel, test-only race fixes; README integrated; 089 host track separate)
Priority: p1 (owner wants push toward ~30 s fast gate/incredible test speed; logic-go suite is ~207 s serial)
Area: logic-go test runtime / Go integration tests / shared persistent service fixtures / parallel test execution / Node-test reduction
Verified against: main `43953c0c6` (2026-12-23; 033/082/088/083/084 merged; 085 merged `fdbc7a512`; 094 active; 089/090 ready; includes 075 path-access baseline, 043 baseline, 418d18ff6 heavy lock, 057 build-loop)
Touches: `logic-go/{test.sh,*-check.mjs,README.md}`, new Go `_test.go`/test harness/fixture packages under `logic-go/` (test-only, no production behavior changes; small test-support exports only if unavoidable and documented), optional `logic-go/Makefile` test targets (preserve merged 085 `fdbc7a512` launcher targets; coordinate active 094 and any launcher Go cmd/Makefile changes), timing docs/JSON additive with merged 033/082/091. Do not edit launcher/profile bin production files or personal init/profiles; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none (088 `de22e2685` provides timing/parallel/lock baseline; 083/084 Go store/option-schema baseline; 085 launcher baseline).
**Hard file conflicts:** `logic-go/test.sh` and `logic-go/README.md` overlap active 048 (container/supervisor/views/test.sh/README overlap — preserve 048's files) and Go test/fixture files overlap 094 only if both touch `profile_store_test.go`/Go test fixtures; coordinate explicit file ownership or wait for 048 before touching `test.sh`/README. 087/089 are host-side; 091 runner tier flags follow 090.
**Doc-only coordination:** logic-go/README/timing/bench schema wording with 048/091/093/094/095/096 — not a launch blocker; lead integrates shared docs. Preserve 075 path-access policy/tests, 043 comparator, 057 build-loop provenance, 418d18ff6 heavy-lock/nested semantics, and assertion/canonical fixture equivalence.

## Goal

Cut the logic-go test suite (~54 stages, ~207 s serial) dramatically by removing
per-check Node process + Go service startup churn: convert most standalone
`*-check.mjs` integration checks into in-process Go tests or shared persistent
service fixture tests, parallelize safe Go tests/stages, and keep a small
protocol/socket/CLI E2E set where process boundaries add unique coverage.
Targets to push toward incredible speed: logic-go full suite **≤30–45 s**
(stretch ≤20 s), fast logic-go subset **≤10–15 s** on the 8-vCPU dev container,
with all current assertions mapped/preserved. This also aligns with the
owner's broader direction to reduce Node/JS runtime/test dependency.

## Current state (do not redo; refresh from 033/088 measurements)

- 043 baseline: `logic-go/test.sh` runs **54 stages**, **206.907 s (~3m27s)**
  serially (build + Go/C scenario/parity tests + many standalone Node
  `*-check.mjs` scripts). Static scan finds ~43 Node check scripts that
  spawn/communicate with the Go service (`trich-service`) using temp
  fixtures/sockets/runtime dirs; some Go tests/builds also run.
- Many checks exercise service operations directly via JSONL/socket/process
  boundaries (Dir, editops, restore, Code/config, protocols, warm pool,
  hardening, path-access, duplicate views, responsiveness, etc.). Some are
  naturally Go package/unit or handler-level tests; others need socket/CLI
  boundary. Stage order includes mutating/shared fixture/order-sensitive
  stages that must stay serial or be isolated.
- 033 (merged `2656c26d3`) adds per-stage timing JSON/summary for `test.sh` and
  runner/lock docs; 088 (merged `de22e2685`) added bounded shell-stage
  concurrency/timing/setup reuse and wall/CPU/wait/startup breakdown;
  075 merged path-access policy/tests (`path-access-check.mjs`, stage 27) is
  baseline; 087 prompt-editor tests are host-mostly but may touch logic-go if
  prompt editor state adds ops.
- Owner/lead scheduling: 083-085 (declarative init, Go-readable profile store,
  Go launcher) may be active around this phase; 084/085 add Go packages/launcher
  under `logic-go/` and may touch Makefile/test files, so coordinate Go
  test/Makefile layout (shared build/test support, build tags, package names)
  and avoid rebasing/overwriting; 090 is test-harness/test-only conversion
  where possible.
- Shared heavy lock (418d18ff6) serializes full runs across worktrees/containers;
  parallel Go tests/stages must run inside one outer lock, inherit
  `TRICH_HEAVY_LOCK_HELD=1`, not nested re-lock/deadlock, and stay within the
  bounded host-load/memory budget (8-vCPU/16 GB, 8g Code default cap).
  `go test`/Go build cache/GOCACHE reuse and temp dirs need care.

## Requirements

- **Measure/classify first:** use 033/088 per-stage timings and add
  measurement of subprocess/process-startup/wait/sleep vs actual work; map all
  54 stages/check scripts and their assertions to:
  1. fast in-process Go unit/package tests (`go test` direct core/service
     functions or handler-level calls with temp fixtures, no Node/service
     process per check);
  2. bounded persistent-service/fixture tests (one Go service process per
     package/shard or shared server with isolated contexts/sockets/temp dirs);
  3. minimal process-boundary E2E (socket/CLI/protocol/stdio/roles/restart/
     warm-pool/executable behavior) that must spawn binaries and remain
     faithful;
  4. serial/order-sensitive/heavy tests with explicit `# serial`/barrier reason.
  Produce an assertion coverage matrix so every current check/assertion is
  preserved or explicitly equivalent (no silent dropping/weakening); full
  suite still covers everything.
- **Convert Node checks to Go/in-process or shared service:**
  - Port standalone `*-check.mjs` assertion groups to Go `_test.go`/
    test-harness code where practical, reusing existing logic-go packages and
    temp fixture builders, with `t.Parallel` for independent tests and
    `-count=1`/timeouts; run `go test ./...` with bounded `-parallel`/package
    concurrency. Keep canonical fixture/state/frame/trace/error assertions
    equivalent; preserve path-access policy (075) and security/redaction/
    bounds checks.
  - For checks that still need a live service, use a reusable persistent
    Go service fixture per test package/shard (unique temp runtime/socket/
    profile/work, token handling, cleanup/reap) or one binary invocation
    covering multiple assertion groups instead of Node process + new service
    per script. Keep a small explicit E2E `*_test.go`/script set for
    protocol/socket/stdio/CLI/roles/restart/warm-pool/large/stress behaviors.
  - Preserve or replace `logic-go/test.sh` stage interface with a clear
    manifest/timing JSON compatible with 033 schema and coverage mapping;
    maintain human-readable pass/fail attribution and optional `--only`/
    `--fast`/`--jobs`/timing output helpful for 091 tiering. Do not hide
    failures behind aggregate `go test` output—surface failing check names/logs.
  - Share build outputs/GOCACHE/warm binary setup safely; avoid duplicate
    service/binary builds; bound memory/CPU with 8 vCPU/16 GB and shared-host
    load; test under 418d heavy lock/no nested deadlock; clean temp dirs and
    no stray service processes even on failure/timeout.
- **Targets/measurement:** before/after full suite and fast subset wall/CPU,
  stage/process counts, startup/wait time; report progress vs logic-go
  ≤30–45 s full (stretch ≤20 s) and ≤10–15 s fast targets. If not met, report
  exact remaining heavy tests/process starts and hand to 091/next phase.
  Keep full assertion/coverage parity; if any test must move to a full-only/
  soak tier, coordinate 091/owner approval and never drop it from full.
- **Docs/tests:** update `logic-go/README.md` test/coverage/timing/concurrency
  docs and coverage matrix; update helper/check scripts and fixture docs;
  ensure focused checks/Go tests cover new test harness itself where useful;
  verify syntax/build/lint conventions (`go test`, `bash -n`, `node --check`
  for any remaining JS) and existing focused checks. No production behavior
  changes except minimal test-only robustness fixes; no token/path leaks; all
  tests use temp dirs.

## Acceptance

- Coverage matrix maps every current 54-stage/check assertion to new Go/
  persistent-service/E2E coverage; full suite PASS with equivalent assertions
  and canonical fixtures; no assertions silently skipped or weakened; fast
  tier/selection documented and representative.
- Before/after measurements under load context: full logic-go suite full and
  documented parallel/fast modes, per-stage/package timing, process/service
  counts, startup/wait/CPU totals; report progress vs ≤30–45 s full (stretch
  ≤20 s) and ≤10–15 s fast targets and remaining bottlenecks.
- `go test`/new harness/remaining E2E all PASS (repeat stress/affected checks);
  no deadlocks with 418d heavy lock; no stray services/temp dirs; timeouts
  deterministic; path/security/token assertions preserved; 075 path-access
  checks still covered.
- Timing JSON/path/token-free additive compatible with 033/043/082/091;
  syntax/build checks pass; docs updated; report branch/hash/files/exact
  commands/results/residual risks to lead.
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init/profile, or
  production behavior changes; commit trich-only with task id in commit
  message.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-090"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-090-logic-tests "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 088 merged at `de22e2685` baseline; sync main and coordinate Go packages/
  Makefile/test.sh with active 094 and preserve merged 085 `fdbc7a512` launcher
  additions; serialize test files with host/test cards 087/089 and timing/bench
  schema/results with merged 033/082/088 and queued 091/092/093. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- Commit trich-only changes with task id in commit message; report
  branch/hash/files, exact commands/measurements, coverage matrix and
  residual risks to lead.
