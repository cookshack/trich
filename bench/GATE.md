# Test gate as a product: latency and flake metrics

The fast/full test gate (`bench/test-gate.mjs`, manifest `bench/test-tiers.json`)
is the repo's verification API. Pass/fail is necessary but not sufficient:
parallel agents depend on its wall time and its determinism. This page defines
the budget and evidence expected for gate changes and clean-head failures.

## Metrics

- `wall_ms`: `meta.elapsed_ms` from a `trich-test-gate/v1` result. Report p50
  and p95 across N repeated runs at the same clean commit; `meta.lock_wait_ms`
  is reported separately and never used to excuse stage latency.
- `cpu_ms`: sum of stage `cpu_ms` in one result (process-tree CPU). Report p50
  and p95.
- Targets stay the existing manifest budgets (`bench/test-tiers.json`): fast
  <=30 s target / <=15 s stretch; full <=120 s target / <=90 s stretch. Timing
  targets remain informational; regression enforcement stays opt-in via
  `bench/perf-gate.mjs`.
- Failure rate: failed-run count / N on a clean unchanged head. The target is
  **0** clean-head failures. A clean-head failure is triaged as either a real
  regression (fix or revert) or a flake (ledger row naming failing stage, log
  excerpt and owner). No automatic or hidden retries: `test-gate.mjs` reports
  the first failure, and repeats are run manually.
- Flake budget: zero known unexplained flakes. A flake observed once is fixed
  with a deterministic wait/log gate or quarantined with an explicit ledger row;
  record the next five clean-head runs for that gate to show it closed.

## Sampling protocol

- Minimum evidence for a gate bake-off/change: N=5 clean-head runs for fast;
  N=3 for full (or N=5 for a context-critical gate). Run from one clean commit
  through the normal gate locks; never run samples concurrently or compare
  samples from different commits.
- Record command, N, wall p50/p95, CPU p50/p95, ok count and failing stage(s)
  in the ledger row. Keep raw JSON in `/tmp/opencode` (not committed) unless
  the committed baseline artifacts (`bench/results/test-gate-*-current.json`)
  are refreshed by the routine provenance capture.
- `bench/gate-stats.mjs` groups results by mode, rejects mixed schemas,
  reports wall/CPU p50/p95, failed stages and git-head consistency, and writes
  JSON with `--json PATH`. Its selftest is
  `node bench/gate-stats-selftest.mjs`.

```
node bench/test-gate.mjs --fast --json /tmp/opencode/gate-fast-1.json
# ... repeat N times serially
node bench/gate-stats.mjs /tmp/opencode/gate-fast-*.json
```

Percentile definition: linear interpolation over sorted samples (p50/p95).
Sample size is small by design, so report min/max alongside p50/p95.

## Current recorded baseline

- 2026-12-23 clean `e828ff0e2` (`bench/results/test-gate-*-current.json`): fast
  single run 33.105 s wall, full single run 102.148 s wall (see `bench/README.md`).
- 2027-01-01 M9-T3 repeat sample: fast best 13.0 s wall; see `LEDGER.md` M9-T3.
- 2027-01-01 M9-T13 clean-head fast-gate audit: base `a79def7b` five runs
  all failed the `logic-go` stage on two stale checks (`path-access-check`
  Dir.link destination/error-code expectations, `audit-fixes-check` removed
  startup auto-discovery). `gate-stats.mjs` reported `failed_runs=5/5`,
  `failed_stages=logic-go`, wall p50 12.567 s / p95 41.815 s (first run
  included build; not a latency baseline). After the logic-go fixes and a
  dir-watch sync-baseline spurious-refresh fix (`a44696c1`), the `logic-go`
  stage passes; the `host-wayland` stage still flakes under gate concurrency
  (`180-ruler-guide` partial/full PPM, `184-context-menu` resize cancel,
  `099-globalkeys` `@home` open; each passes standalone and at low jobs) and a
  stale host filter count (`081-m8-command-filter` expected 23 vs 24 with
  `dir edit`) was fixed. No valid green p50/p95 baseline yet: record the
  five-run fast/full sample here once host flake work lands.
