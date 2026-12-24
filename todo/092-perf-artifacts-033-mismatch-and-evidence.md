# 092 — Perf artifacts: recapture after 033 timing-schema changes, fix failing provenance selftests, and record phase-1 timing evidence

Status: done: completed via merged 086 `148865b85` (captured clean at reachable post-088/post-085 `6f1a8fdae`); planner verification on main `43953c0c6` PASS: `check-perf-provenance.mjs`, `check-build-provenance.mjs`, `perf-gate-selftest.mjs` 42/42. 086 added expanded measured-harness coverage (`host-wayland/tests/run.sh`, `host-wayland/test-headless.sh`, `logic-go/test.sh`, `m4/check.mjs`, `m4/combined-host.sh`, `m5/check.mjs`, `m5/perf.mjs`, `m5/workflow-host.sh`, `oracle/run.mjs`), `test-suite-capture.mjs` cpuAffinity, recaptured all 5 forward artifacts + build-loop-032 clean at `6f1a8fdae`, aligned README schema-validation claims, and added the explicit phase-1 before/after target-progress table in `bench/LATENCY.md` (full m5/check 293307 ms meets ≤300 s under CPU-0 pin; routine capture dedup achieved; fast-subset ~79.6 s miss/residual bottlenecks left to 093/089-091).
Priority: p1
Area: performance artifacts / provenance validation / 033 phase-1 timing evidence
Verified against: main `43953c0c6` (2026-12-23; merged 033 `2656c26d3`+follow-up `fe4096282`, 082 `b6de3f95b`, 088 `de22e2685`, 075 `2241296d3`, 083 `2734c95ec`, 084 `6a9050315`, 085 `fdbc7a512`, 086 `148865b85` captured at `6f1a8fdae`; 048 active; 089/090/094/095/096 ready; 091/093 queued)
Touches: `bench/{README.md,LATENCY.md,check-perf-provenance.mjs,perf-gate-selftest.mjs,test-suite-capture.mjs}` and `bench/results/{latency,host-tests,test-suite,m5-perf,build-loop}-current.json`; small doc/evidence wording in `host-wayland/README.md`, `logic-go/README.md`, and `m5/README.md` only if needed for the timing table. No production source changes.
Conflicts: completed by merged 086 `148865b85`; no worker needed. Future bench/timing docs/results changes (093 phase-2 evidence, 089/090/091 test-runtime changes) serialize with merged 086 baseline and recapture after any measured-harness changes. Preserve 033 routine-capture dedup/additive timing schema/generous opt-in budgets, 082 reachability/negative checks, 057 build-loop anchor/root reporting, 043 comparator hardening/CLI, 056 launcher provenance, and 418d18ff6 shared heavy lock. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
## Goal

Restore green committed provenance/self-test checks after todo 033 changed the
timing harness, ensure the committed forward perf artifacts actually carry
033's additive timing schema and trace to a clean reachable post-033 commit,
and record the required phase-1 before/after timing table and target progress.

## Current state (5df142ff0 recapture done; remaining gaps)

- `5df142ff0` refreshed all five committed forward artifacts at clean
  reachable `fe4096282` (latency, build-loop, host-tests, test-suite, m5-perf),
  with 033's additive timing schema/counts restored; `check-perf-provenance.mjs`
  PASS, `check-build-provenance.mjs` PASS, and `perf-gate-selftest.mjs` PASS
  32/32 on current main. Bench README/LATENCY hashes and numbers now point at
  `fe4096282`.
- Remaining provenance gap on main: `check-perf-provenance.mjs` `measuredHarnessCode`
  still only covers `latency.mjs`, `test-suite-capture.mjs`, `build-loop.mjs`,
  `host-wayland/Makefile`, `logic-go/Makefile`; it omits
  `host-wayland/tests/run.sh`, `host-wayland/test-headless.sh`,
  `logic-go/test.sh`, and `m5/check.mjs`. Active 086 WIP `59b999579`/`0cf313dfd` already
  adds those timing files (plus `m4/check.mjs`, `m4/combined-host.sh`,
  `m5/perf.mjs`, `m5/workflow-host.sh`, `oracle/run.mjs`) and
  `test-suite-capture.mjs` cpuAffinity; coordinate/rebase on 086 instead of
  re-adding them. `check-build-provenance.mjs` only
  compares `build-loop.mjs`/host+logic Makefiles. Future timing-harness changes
  can still pass stale measurements. 088 merged `de22e2685` changed those
  harness files, so extending coverage now requires recapturing all five
  artifacts on a clean reachable post-088 commit.
- README overclaim remains: it says `check-perf-provenance.mjs` and
  `perf-gate-selftest.mjs` enforce reachability/reject fabricated hashes and
  validate the additive timing schema; `check-perf-provenance.mjs` only does
  provenance/reachability/path-token-typed audit, while the additive schema
  checks live in `perf-gate-selftest.mjs`. Fix the wording or add schema
  validation.
- Phase-1 evidence: `5df142ff0` added refreshed numbers in `bench/LATENCY.md`
  (host feature 306761 ms / runner 209660 ms, top-level 66738 ms, full-check
  equivalent 373499 ms, logic-go 187981 ms, m5/check 454583 ms, routine
  capture 454603 ms) with load context/commands, but there is still no explicit
  before/after target-progress table/status against phase-1 targets (full
  m5/check ≤300 s median, fast subset ≤60–90 s, capture dedup) and residual
  bottlenecks for 088/089-091; full gate ~454.6 s still misses ≤300 s while
  routine capture ~7.6 min replaces the old ~19 min duplicated capture. The
  `5df142ff0` numbers are pre-088; recapture should also record 088's stage/
  host improvements and remaining fast-subset target/bottlenecks.
- 033 implementation remains intact; 5df142ff0 refreshed artifacts/checks and
  selftest is green 32/32; 088 merged `de22e2685` improved test runtime
  (logic stage 54/54 jobs3 46 s warm; host 69/69 jobs3 122 s vs 295 s).

## Requirements

- Recapture all five committed forward artifacts on a clean checkout of a
  reachable merged commit containing 088's harness changes (e.g. `de22e2685` or
  later clean main; recheck if 089/090 land first; do not capture on a
  dirty/pre-rebase branch or merely rewrite `meta.gitHead` while keeping old
  numbers). Use documented `test-suite-capture.mjs` routine mode (isolated only
  if needed) plus headless `latency.mjs baseline --repeat 2` and `build-loop.mjs`
  under the shared heavy lock with clean provenance/loadavg/path-free metadata;
  update README/LATENCY tables/commands and reachable hashes.
- Confirm the recaptured `results/test-suite-current.json` contains 033's
  additive timing schema (`top_level_scripts` 4, `logic_go_stages` 54 with
  id/name/status/wall_ms, `logic_go_stage_count: 54`, `m5_check_stages` with
  wall_ms, `slowest`, `timing_schema`, `meta.capture_mode`/`host_jobs`) and
  `results/host-tests-current.json` contains `kind`/`with_toplevel`/
  `feature_selected`/`toplevel_selected`; preserve old fields/threshold
  compatibility.
- Strengthen/align provenance validation: extend `check-perf-provenance.mjs`
  measured-harness coverage to include the timing files that affect recorded
  numbers (`host-wayland/tests/run.sh`, `host-wayland/test-headless.sh`,
  `logic-go/test.sh`, `m5/check.mjs`, plus existing capture/build/Makefile
  files; adjust `check-build-provenance.mjs` only if needed), and either make
  `check-perf-provenance.mjs` validate the additive timing schema or correct
  the README claim. Keep `perf-gate-selftest.mjs` green (update count/negative
  coverage if added) and do not weaken reachability/clean/path-token-typed
  checks. Recapture at the clean reachable post-088 commit when adding these
  files (088 harness edits have landed); if 089/090 land first, recapture again
  after them.
- Record the missing explicit 033 phase-1 before/after timing evidence in
  bench docs (README/LATENCY or dedicated section): use the refreshed
  `fe4096282` numbers with load context/commands for full host check default +
  bounded parallel (`HOST_TEST_JOBS=2`/3), top-level scripts integrated into
  runner, `logic-go/test.sh` 54-stage timing, `m5/check.mjs` per-stage timing,
  routine capture wall vs old isolated (~19 min), fast worker subset, counts
  (65 features + 4 top-level, 54 logic-go stages, 12 m5 stages), and explicit
  target-progress status (full m5/check ~454.6 s still misses ≤300 s median;
  fast subset ≤60–90 s; routine capture dedup achieved) plus residual
  bottlenecks for 088/089-091. Do not claim completion without the table.
- Update bench docs to remove overclaims and match actual behavior/commands:
  committed artifact contents, selftest count, provenance check scope, routine
  vs isolated mode, and 033 phase-1 evidence. Keep 033's timing schema/generous
  opt-in budgets/README counts and 082's reachability/negative tests preserved.

## Acceptance

- `node bench/check-perf-provenance.mjs` PASS,
  `node bench/check-build-provenance.mjs` PASS, and
  `node bench/perf-gate-selftest.mjs` PASS (with updated count) on
  merged main; every forward artifact has a clean reachable post-088 `gitHead`,
  valid loadavg, path/token/typed-text-free JSON, and matching expanded
  measured-harness code (including run.sh/test-headless.sh/logic-go test.sh/m5
  check.mjs).
- Committed `test-suite-current.json`/`host-tests-current.json` include the
  033 additive timing fields and counts; docs hashes, numbers, commands, and
  selftest/check scope statements match committed files exactly; no old
  pre-033 artifact numbers are mislabeled under a new hash.
- Bench docs contain a concrete before/after phase-1 timing table with load
  context, commands, counts, target progress, and residual bottlenecks for
  088/089-091 (or explicit linked measurement section).
- `perf-gate.mjs` baseline-vs-self PASS for latency, build-loop, host-tests,
  test-suite; `node --check` on touched bench scripts passes; 033 routine
  capture/host/logic/m5 README/check semantics preserved; 056/057/082/043
  provenance/comparator/lock behavior preserved.
- Report branch/hash, files changed, exact recapture/measurement commands,
  results/counts, new selftest count, and residual limitations. No
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-092"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-092-perf-evidence "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- `5df142ff0` recaptured all five forward artifacts at clean reachable
  `fe4096282` and restored provenance/selftest 32/32, but 088 merged
  `de22e2685` changed measured harness files afterward. Sync main and recapture
  all five at a clean reachable post-088 commit while extending measured-
  harness coverage; completed by merged 086 `148865b85` (no worker needed).
  Future bench/results/docs work (093 phase-2 evidence, 089/090/091) builds on
  merged 086 and recaptures after measured-harness changes.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, exact commands/measurements, selftest count, and
  residual risks to the lead.
