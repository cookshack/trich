# 093 — Todo 088 phase-2 evidence: committed before/after timing breakdown, full-gate PASS proof, and m5-perf failure disposition

Status: done: merged `e82d559f9` (`bench/LATENCY.md` phase-2 before/after evidence + `m5/README.md` m5-perf disposition; clean logic reruns 54/54 serial 144.2s -> jobs3 76.8s on `391eee083`; host/logic README summaries integrated by lead; 088/086/092/094/081 merged)
Priority: p1
Area: test runtime evidence / timing docs / m5-check verification
Verified against: main `43953c0c6` (2026-12-23; merged 088 `de22e2685`, 033 `2656c26d3` + `fe4096282`, 082 `b6de3f95b`, 075 `2241296d3`, 083 `2734c95ec`, 084 `6a9050315`, 085 `fdbc7a512`, 086 `148865b85` captured at `6f1a8fdae`; 092 completed via 086; 048 active base `148865b85`; 089/090/094/095/096 ready; 091 queued)
Touches: `host-wayland/README.md`, `logic-go/README.md`, `m5/README.md`, and an explicit phase-2 timing/evidence section or linked table in `bench/LATENCY.md` (build on merged 086/092 phase-1 table at `6f1a8fdae`); `m5/{check.mjs,perf.mjs}` only if a verified test-only m5-perf timing/cleanup bug is found. No production behavior changes and no new tight wall-clock gates.
Conflicts: **Hard deps:** none (088 `de22e2685`; 086 `148865b85`/092 merged; 091 is coordination only).
**Hard file conflicts:** none for the docs-only evidence work; `m5/{check.mjs,perf.mjs}` only if a verified test-only m5-perf bug is found and must not overlap 091/090 edits to those files.
**Doc-only coordination:** shared `host-wayland/README.md`, `logic-go/README.md`, `m5/README.md` with active 048 and 089/090/094/095/096, and `bench/LATENCY.md` with 091 — not a launch blocker; lead integrates wording at merge. Preserve 088's shared/private Weston modes, 033 timing schema/generous opt-in budgets, 043 comparator hardening, 056/057/082 provenance, and 418d18ff6 nested heavy-lock semantics. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Close the acceptance-evidence gap left by merged todo 088: record the required
before/after phase-2 timing table with load/heavy-lock context, exact commands,
counts, wall/CPU/wait/process/Weston/service breakdown, fast-subset timing and
target progress in committed docs; prove full host and logic-go suites PASS in
both default and bounded parallel modes after 088; and resolve/document the
observed full `m5/check` 10/11 result (m5-perf warm first-frame budget failure)
under the new default nested concurrency.

## Current state (reviewing merged 088 on `31be3e45a`)

- 088's status line and the host/logic/m5 README updates describe the new
  behavior (shared runner Weston, `--with-toplevel`, bounded logic-go stage
  concurrency, m5 nested defaults), but **no committed before/after timing
  table** exists beyond the one-line status summary: no loadavg/heavy-lock
  context, exact commands, per-stage slowest summary, wall/CPU/wait/process/
  Weston/service breakdown, measured fast-subset wall, or explicit
  phase-2 target-progress/residual-bottleneck section for 089-091. The card
  says "before/after vs 033 baseline recorded" and acceptance requires the
  table and breakdown be reported, but repo docs/cards do not contain them.
- Review measurements on current main (clean canonical checkout, under the
  shared heavy lock via normal runner entry points):
  - `logic-go/test.sh --jobs 3 --json /tmp/opencode/logic-088-review.json`
    PASS 54/54 stages in `total_wall_ms=59684` (~59.7 s; slowest: Go unit
    tests 16196 ms, service-responsive 11463 ms, dir-latency 7753 ms,
    agent-cli socket-demo 5433 ms, large-file 4961 ms; counts total=54 pass=54
    fail=0 unrun=0).
  - `host-wayland/tests/run.sh --with-toplevel --jobs 3 --json /tmp/opencode/host-088-review.json`
    PASS 69/69 scripts (65 features + 4 top-level, skipped=0) in
    `total_wall_ms=123156` (~123.2 s) with no leftover runner temp/log dirs
    from that run.
  - `run.sh --fast --jobs 3 --json /tmp/opencode/host-088-fast.json` PASS
    63 selected / 2 skipped in `total_wall_ms=79590` (~79.6 s), which still
    misses 088's ≤60 s fast-subset target (consistent with the status line's
    deferral to 089-091, but the actual number is not documented).
  - `bash -n`/`sh -n` and `node --check` on all changed 088 scripts/mjs PASS;
    `check-perf-provenance.mjs`, `check-build-provenance.mjs`, and
    `perf-gate-selftest.mjs` (32/32) PASS on `31be3e45a` only because the
    measured-harness list omitted changed 088 harness files before 086 landed
    expanding/recapturing that after 088).
- 088 completion reports `m5/check` 10/11 with an "existing marginal m5-perf
  warm first-frame budget flake in this container". No committed command/log,
  failing budget metric/value, serial-vs-parallel comparison, or follow-up
  disposition exists, so the acceptance requirement to preserve m5 stage
  semantics/lock behavior and report residual risks is not demonstrated for
  the changed m5 default nested concurrency.
- Review did not reproduce a functional defect in 088's runner/concurrency
  implementation: the parallel host and logic runs above passed, `test-editops.sh`
  ran both modes concurrently inside the 69-script pass, and serial-only 078
  tagging / shared-Weston fallback code paths look intact. The concrete gap is
  missing required evidence/disposition and stale post-merge queue wording.

## Requirements

- Add a committed **phase-2 before/after timing evidence section** (host/
  logic/m5 README or linked `bench/LATENCY.md` section, building on the merged 086/092 phase-1 evidence)
  containing:
  - clean-main loadavg/heavy-lock context and exact commands for 033 baseline
    vs post-088 measurements;
  - full host check default serial (post-088 PASS run, not just "default 295s"
    inference) and bounded parallel (`--with-toplevel --jobs 3`, and jobs=2 if
    available), with selected/skipped counts, PASS totals, wall and slowest
    scripts;
  - full logic-go suite default serial (post-088 PASS) and `--jobs 3` (and
    serial-vs-parallel stage counts/timing JSON), slowest stages, and
    confirmation of all 54 stages / no skips;
  - full `m5/check` post-088 default nested concurrency result (or honest
    blocker if not rerun), per-stage counts/timings, and fast-subset measured
    wall (`--fast`, 63 selected + 2 explicit skipped at jobs=3 ~79.6 s) plus
    target progress: host full ~123 s meets ≤3–4 min, logic jobs3 meets
    phase-2 goal, fast subset misses ≤60 s and remains for 089-091;
  - measured wall/CPU/wait/sleep/subprocess/Weston/service breakdown or
    documented static+measured estimates sufficient to show where remaining
    critical paths are (e.g. Go unit tests, service-responsive soaks, dir
    latency, editops/078/top-level startup, host per-script service setup), and
    a short residual risk list for 089-091;
  - repeat/flake evidence for `078` and `118` serial and parallel with exact
    commands/results.
- Resolve and document the `m5/check` m5-perf outcome:
  - run `node m5/check.mjs` (or the minimal reproducible sequence
    for its m5-perf stage) under the post-088 defaults and, if it fails,
    capture the exact failing budget check/metric/value; compare with
    `HOST_TEST_JOBS=1 TRICH_LOGIC_TEST_JOBS=1` and standalone
    `node m5/perf.mjs` to determine whether it is a pre-existing
    container/warm-first-frame variance or a regression caused by 088's
    default concurrency/shared Weston cleanup;
  - if test-only 088 code causes it (e.g. stray processes/temp/load or m5
    nested env propagation), fix it in the test harness/m5 check with no
    assertion weakening; if pre-existing variance, document the observed
    values/load context and create/record a clear follow-up/disposition rather
    than claiming full m5 pass. Keep all 12 m5 stage names/order/skip flags and
    heavy-lock inheritance unchanged.
- Update docs to state exactly what was verified (including the m5 result and
  fast-subset miss) and remove stale "active 088"/"WIP e975c560c" wording from
  current queue/conflict notes in `todo/README.md` sections that
  describe in-flight work (088 is merged; 083 merged `2734c95ec`; 084 merged `6a9050315`; 086 merged `148865b85`, completing 092), without
  rewriting historical planner-sync entries. Coordinate bench numbering/hashes
  with merged 086/092 evidence so cards reference one consistent post-088 capture/evidence
  set.

## Acceptance

- Committed docs contain the phase-2 before/after table with load/lock
  context, exact commands, counts (65 features + 4 top-level, 54 logic-go
  stages, 12 m5 stage names), slowest summary, breakdown/target progress,
  fast-subset measured timing, 078/118 repeat evidence, and residual
  bottlenecks for 089-091; numbers match reproducible runs on reachable
  main/branch with clean status.
- Full host suite PASS in default and bounded parallel modes, full logic-go
  suite PASS in default and bounded parallel modes, timing JSON path/token-free
  and additive-compatible (54 rows/schema preserved), no stray weston/services/
  temp dirs from reruns; `m5/check` m5-perf failure has a concrete measured
  disposition (fixed or documented pre-existing with evidence/next card).
- `bash -n`/`sh -n`/`node --check` on touched scripts PASS; existing 033/043/
  056/057/082 provenance/comparator/lock behavior preserved; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits; report branch/hash, files,
  exact commands/measurements, and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-093"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-093-phase2-evidence "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Coordinate `bench/LATENCY.md`/README timing-section wording with queued/
  merged 086 `148865b85`/completed 092 recapture (`6f1a8fdae`); reuse
  its clean reachable commit/hashes and avoid duplicate conflicting tables.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact commands/load context/results,
  m5-perf disposition, and residual risks to the lead.
