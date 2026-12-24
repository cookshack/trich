# 091 — Test tiering, 30-second fast gate, sharded orchestration, and enforced timing budget

Status: done: merged `ff520e6ad` (2026-12-23; integrated 089 runner-native host tiers; fast gate PASS 23.08s wall warm / 32.99s cold, full gate PASS 103.24s wall [<=120s target met]; coverage matrix 138 full/95 fast; lead follow-up refreshes committed forward provenance artifacts and checks)
Verified results: host 73 full (68 feature + 5 top-level) / 65 fast, logic-go 54 full / 26 fast, m5 11 full (9 selected + 2 replaced) / 4 fast; `test-coverage.mjs` parity PASS; `test-gate-selftest.mjs` 15/15 PASS; `bench/TEST-TIERS.md` regenerated.
Priority: p1 (owner wants push toward incredible test speed: 30 s fast worker gate, full all-coverage gate pushed as low as possible)
Area: test tiering / fast-gate + full-gate orchestration / sharding / lock policy / timing regression budget + provenance
Verified against: main `43953c0c6` (2026-12-23; merged 033/082/088/083/084; 085 merged `fdbc7a512`; 094 active; 089/090 ready; includes 043 baseline, 057 build-loop/provenance, 418d18ff6 heavy lock; 091 queued)
Touches: `m5/{check.mjs,README.md}`, `host-wayland/{tests/run.sh,tests/lib.sh,Makefile,README.md}` (orchestration/tier flags only after 033/088/089 coordination), `logic-go/{test.sh,README.md}` (tier/selection flags after 033/088/090), new test-tier orchestrator/selector helper under `bench/` or `bin/` (e.g. `test-gate.mjs`), `bench/{README.md,LATENCY.md,PROPOSED-BUDGETS.md,test-suite-capture.mjs,perf-gate.mjs,perf-gate-selftest.mjs,results/*}` additive, minimal `todo/README.md` test-pattern/runbook wording (coordinate lead). No production host/logic/launcher behavior changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** final gate integration is blocked on 089 (host persistent/in-process tests) and 090 (logic-go in-process/shared-service tests); coverage-matrix/design and m5 orchestration can start now on merged 088/033/082/086 baselines.
**Hard file conflicts:** host/logic runner flags and `tests/run.sh`/`logic-go/test.sh`/Makefile files overlap 089/090 once those edit the same files; `m5/check.mjs`/`m5/perf.mjs` overlap 093 only if 093 finds a verified test-only bug; active 048 logic-go test.sh overlap until 048 merges.
**Doc-only coordination:** `bench/{README,LATENCY,PROPOSED-BUDGETS}.md`, provenance/schema wording and m5 docs with 093 (and merged 086) — not a launch blocker for the design portion; lead integrates shared docs. Preserve 043 comparator hardening, 056/057/082 provenance, 418d18ff6 heavy-lock semantics, and all existing assertions/coverage.

## Goal

Define and implement a real fast/full test tier system so workers get a
**≤30 s fast worker gate** (stretch lower) while the **full gate still runs
every existing assertion** and is pushed toward **≤2 min** (stretch ≤90 s)
after 089/090 host/logic rewrites. Replace duplicate capture with one
sharded orchestration path, enforce a generous opt-in timing regression budget
in the lead/merge gate with clean provenance, and document a coverage matrix so
speed never comes from silently skipped tests.

## Current state (do not redo; refresh from 033/088/089/090 measurements)

- Pre-033 baseline: `m5/check.mjs` 594.748 s; full capture 1,142.941 s
  (~9 min duplicated host+logic); host equivalent 338.252 s (65 feature +
  4 top-level scripts); logic-go 206.907 s (54 stages); other m5 stages ~50 s.
- 033 (merged `2656c26d3`) delivers per-stage/timing JSON for host/top-level/
  logic-go/m5, top-level scripts in runner, bounded host jobs, capture dedup,
  opt-in `perf-gate` budget/docs; phase-1 targets full ≤300 s, fast ≤60–90 s.
- 088 (merged `de22e2685`) delivered bounded logic-go stage/host parallelism,
  shared Weston/setup reuse, sleep removal/flake fixes, breakdown (wall/CPU/
  wait/startup); targets full ≤3–4 min, fast ≤60 s.
- 089 (queued phase 3 host) converts host logic to in-process/direct C tests
  and real-Wayland E2E to persistent fixtures/sharded harness, splits slow
  scripts (`test-editops.sh` ~47 s), targets full host ≤45–60 s, fast host
  ≤10–15 s. 090 (queued phase 3 logic-go) converts Node check scripts to
  in-process/shared persistent Go service tests, keeps minimal E2E, targets
  full logic-go ≤30–45 s (stretch ≤20 s), fast ≤10–15 s. Both preserve
  coverage matrices/full assertions.
- 418d18ff6 heavy lock: full heavy runs across worktrees/containers acquire
  `flock` on common git dir (`TRICH_HEAVY_LOCK`, `TRICH_HEAVY_LOCK_HELD=1`
  nested); focused host `--only`/`--list` skip lock. 8-vCPU/16 GB container,
  8g default Code cap; shared host load spikes; full runs must stay bounded
  and no deadlock. 091 must decide/implement lock policy for fast vs full
  tiers (e.g. fast gate lighter/lock-free-safe vs full outer lock) without
  letting concurrent heavy suites distort timing or OOM.
- 043/082/057 bench/provenance: `perf-gate.mjs` compares test-suite schema
  against baseline (opt-in, no tight gates in default `make check`); 082 merged
  (`b6de3f95b`) reachability/path-free recapture; 086 launcher/init bench; 057 build-loop;
  timing artifacts must be clean reachable commits/no paths/tokens/typed text.
- 033 runner supports `--only`/`--fast`/`--jobs`/JSON; 089/090 will add
  harness/coverage manifests; `m5/check.mjs` supports skip flags
  (`--skip-oracle`, `--skip-real`, `--with-workflow`, `--skip-workflow`) and
  runs build/fixture/logic-go/demos/host/m4/contracts/oracle/perf/workflow.

## Requirements

- **Coverage matrix + tier definition (start after 033/088, finalize with
  089/090):**
  - Enumerate every current assertion/test/script/stage from host, top-level
    host, logic-go, m4/m5/contracts/oracle/perf/workflow with counts and tier
    assignment. Tiers:
    1. **fast worker gate** — target **≤30 s** median/stretch lower on 8-vCPU
       dev container; representative high-signal coverage: fast in-process/unit
       tests, protocol/service smoke, focused host E2E smoke, canonical
       compile/build sanity; selected deterministically, sharded/parallel;
    2. **full gate** — **all existing assertions/E2E/canonical pixel checks**,
       no silent skips; target **≤2 min** after 089/090 (stretch ≤90 s);
       parallel/sharded across 8 vCPUs within memory/load limits;
    3. **soak/nightly** only if truly heavy/stress tests make full target
       impossible—requires explicit owner/lead decision, must still be mapped
       and runnable; default full gate keeps current coverage unless approved.
  - Provide coverage-parity check/report proving fast tier is a documented
    subset (not accidental) and full tier preserves current assertion/test
    counts/canonical fixtures; no test deleted/moved silently.
- **Orchestration/sharding (build on 033/088/089/090, avoid duplicate work):**
  - Add a unified test-gate orchestrator (or extend m5/check/runner cleanly)
    with explicit `--fast` vs `--full` modes, sharding/parallel jobs, per-tier
    and per-stage wall/CPU/status JSON, deterministic failure attribution,
    exact skipped/selected lists, and bounded memory/load; preserve existing
    `m5/check` skip flags/semantics and standalone runner commands.
  - Run independent host/logic/m5 stages concurrently where safe and shards
    across available cores; avoid duplicate host/logic runs (033 capture dedup
    applies to baseline too); longest-first scheduling; no shared temp/port/
    fixture collisions; cleanup/timeout guarantees; handle partial failures
    without orphaned Weston/service processes.
  - Define lock policy: full heavy gate uses single outer `with-heavy-lock`;
    fast gate either uses a distinct lightweight lock or proven-safe concurrent
    mode, must not deadlock with full lock nor let fast+full concurrently
    OOM/distort budgets; document env overrides and measure under lock wait vs
    test time; ensure nested calls inherit held lock env.
  - Targets/reporting: measure fast gate (median/max over 5 runs with loadavg)
    targeting **≤30 s** (stretch lower); full gate all-coverage target **≤2 min**
    (stretch ≤90 s); routine capture/gate derives from one run (no ~19 min
    duplicate); report actual numbers and hand remaining bottlenecks to next
    card if missed. Do not add tight wall-clock pass/fail gates to default
    `make check`/hooks.
- **Regression budget/provenance (coordinate merged 082/086 `148865b85`; 092 completed via 086):**
  - Establish clean, reachable-commit baseline(s) for fast and full tiers via
    existing capture/perf-gate pipeline (additive schema; preserve 043/056/057/
    082 comparator/reachability/path-free checks; extend selftest negatives
    as needed). Generous env-overridable gross-regression thresholds for fast/
    full wall/CPU/stage metrics and coverage-count invariants (e.g. fail/report
    if fast/full assertion count drops or full gate regresses grossly); run in
    lead/merge runbook (opt-in, not default tight gate).
  - Update `bench/README.md`/`LATENCY.md`/`PROPOSED-BUDGETS.md`, m5/host/logic/
    `todo/README.md` worker pattern with exact fast/full commands, tier matrix,
    lock notes, JSON paths and lead runbook (fast for workers, full for
    lead/round/landing, provenance refresh after test additions).
- Preserve security/cleanup/token/redaction; all tests temp dirs; no production
  behavior changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; coordinate bench
  schema/results with merged 033/082/085/086 `148865b85` and queued 093, and all test file
  changes with 088/089/090.

## Acceptance

- Coverage matrix committed/documented with exact counts/selection:
  fast tier documented subset + full tier preserves all current assertions/
  canonical fixtures; automated manifest/check verifies no accidental skip;
  heavy/soak exclusions (if any) explicitly owner-approved.
- Measured fast gate **≤30 s** (median/max, 8-vCPU dev container, load
  context; stretch lower) and full gate target **≤2 min** (stretch ≤90 s) or
  detailed residual bottleneck report if target missed; full gate has no
  duplicate host/logic run; lock wait/performance reported; full PASS and fast
  PASS under documented modes; no deadlocks/stray Weston/services/temp dirs.
- Unified orchestrator/runner flags/JSON/failure attribution verified;
  existing commands still work; timing suite schema additive compatible with
  033/082/043; `perf-gate` baseline-vs-self/selftest PASS including fast/full
  and coverage-count negative tests; artifacts clean reachable/path/token-free
  per 082.
- `bash -n`/`sh -n`, `node --check`, focused Go/host/logic/m5/bench checks
  PASS; docs/runbook updated; report branch/hash/files/exact commands/results/
  residual risks.
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init/profile, or
  production behavior changes; commit trich-only with task id in commit
  message.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-091"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-091-test-tiers "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Start design/coverage mapping now after merged 088 (033 merged); final
  runner/tier/budget integration after 089/090; coordinate host/logic runner
  edits with 089/090 and bench/provenance/schema/docs with merged 082/queued
  086 `148865b85`/093 (092 completed via 086). Preserve existing
  tests/commands and lock semantics; never touch personal init/profiles or
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- Commit trich-only changes with task id in commit message; report
  branch/hash/files, exact commands/measurements, coverage matrix/parity and
  residual risks to lead.
