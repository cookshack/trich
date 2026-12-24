# 033 — Test throughput phase 1: bounded orchestration, per-stage timing, and regression budget

Status: done: merged `2656c26d3` + follow-up `fe4096282` + refreshed baseline artifacts `5df142ff0` (phase 1 complete: top-level host scripts integrated into timed runner, host/logic/m5 per-stage timing JSON/docs, bench routine-capture dedup + additive timing schema/generous opt-in budgets/selftest coverage, editops restored-samples watcher settle fix, watch-scope quiet assertion fix; 082 merged then bench artifacts recaptured clean at reachable `fe4096282`: routine capture ok:1 all 12 m5 stages PASS, build-loop PASS, latency 23/23 x2 PASS, provenance/selftest 32/32 PASS)
Priority: p0 (owner + performance investigator found test speed is blocked by 033; full gate ~10 min + ~19 min capture; shared heavy lock serializes runs)
Area: test infrastructure / orchestration + timing / regression budget / capture deduplication
Verified against: main `43953c0c6` (2026-12-23; merged 033 follow-up+082+088; 075 merged; 083 merged `2734c95ec`; 084 merged `6a9050315`; 089/090 ready; 092 done via merged 086 `148865b85`; includes 043/057/418d18ff6 lock)
Touches: `host-wayland/{Makefile,tests/run.sh,tests/lib.sh,tests/[0-9]*.sh,test-clipboard.sh,test-saveas.sh,test-editops.sh,test-keys.sh,README.md}`, `logic-go/{test.sh,README.md}` (timing summary only here; deep parallelization in 088), `m5/{check.mjs,README.md}`, `bench/{test-suite-capture.mjs,perf-gate.mjs,perf-gate-selftest.mjs,README.md,results/test-suite-current.json,results/host-tests-current.json}` (additive; merged 082 baseline, later bench work coordinates merged 086 `148865b85`/093 (092 done via 086)), `bin/with-heavy-lock` only if lock semantics need a small fix, and minimal `todo/README.md` test-pattern wording only if commands/defaults change (coordinate lead). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init/profiles, or production behavior/canonical fixtures except test-only robustness fixes.
Conflicts: done; 033 merged `2656c26d3` with follow-up `fe4096282`, 082 merged `b6de3f95b`, and 088 merged `de22e2685`. 033 order 033 -> 088 is satisfied; 088 built on 033's timing/runner/lock/capture schema; further host/logic test-runtime work is queued in 089/090, so serialize overlapping host/logic test edits with them. 075 is merged (`2241296d3`, path-policy baseline). Preserve 033 timing schema/results, 043 comparator hardening, 056/057/082 provenance, and 418d18ff6 shared heavy lock; keep assertion coverage/meaning identical. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Cut routine full-gate wall time and eliminate redundant capture work with low-risk
orchestration/timing changes, while making per-stage test time observable and
protected by a generous, opt-in regression budget. Leave invasive test-runtime
refactors (logic-go stage parallelism, shared Weston, fixed sleeps, flake
fixes) to 088, and deeper persistent-fixture/in-process conversion to phase-3
cards 089-091.

Concrete phase-1 targets on the 8-vCPU dev container (ratified with lead; keep
environment overrides and generous headroom): full `m5/check` **≤300 s median**
from ~595 s, routine full capture no longer ~19 min duplicate (materially
closer to gate time), and a representative fast worker subset **≤60–90 s**.
Report actual results and hand remaining bottlenecks to 088/089-091 if missed.

## Current state (do not redo)

- Green-main baseline in `bench/results/test-suite-current.json` /
  `host-tests-current.json` (todo 043; provenance cleanup merged in 082):
  - `node m5/check.mjs` full gate **594.748 s (~9m55s)**, 12 stages
    pass (host + logic-go dominate; m5 stages currently record only name/status,
    no wall ms).
  - `test-suite-capture.mjs` full capture **1,142.941 s (~19m03s)** because it
    runs host features/top-level scripts, logic-go, and m5/perf individually
    **and then** runs `m5/check.mjs`, which itself runs full host + logic-go
    again (~9 min duplicated work).
  - Host features: 65 scripts, 268.314 s script sum (+~1.2 s runner overhead;
    `jobs=1`, sequential); top-level scripts outside runner: 69.938 s
    (`test-editops.sh` 47.167, `test-keys.sh` 12.676, `test-saveas.sh` 5.227,
    `test-clipboard.sh` 4.868); host full-check equivalent **338.252 s
    (~5m38s)**. Slowest feature scripts: `078-m7-tree-sitter.sh` ~14.6 s,
    `111-code-prompt-history.sh` ~10.1 s, `080-m8-feedback-close.sh` ~9.6 s,
    `101-messages.sh` ~9.5 s (no single multi-minute outlier).
  - `logic-go/test.sh`: **54 stages**, **206.907 s (~3m27s)**, serial, no
    per-stage timing JSON yet (prints stage output only).
  - `m5/perf.mjs` 1.868 s; other m5 stages (fixture/demos/m4/contracts/oracle/
    workflow) make up the rest of the 594.7 s.
- `host-wayland/tests/run.sh` already has `--list`, `--only`, `--fast`
  (`077`/`078` tagged slow), `--jobs N` (default 1, env
  `TRICH_HOST_TEST_JOBS`), per-script timeout, `--json` per-script wall_ms/
  status/exit/slowest. Top-level host scripts are still run serially by
  `Makefile check` outside the timed/parallel runner. Some scripts need
  `# serial: 1`; each currently starts its own temp/runtime/Weston/service
  (deep startup/sleep work is 088).
- `logic-go/test.sh` runs all 54 stages serially; individual checks spawn
  their own Go service/temp fixtures; shared binary setup/ordering needs care
  before parallelizing (088).
- `m5/check.mjs` runs build/fixture/logic-go/agent-cli demos/host/m4/contracts/
  oracle/perf/workflow sequentially; stage result JSON has no timing fields.
  Existing `--skip-oracle`, `--skip-real`, `--with-workflow`, `--skip-workflow`
  semantics must remain.
- 043 added `bench/test-suite-capture.mjs`, `results/test-suite-current.json`
  and test-suite support in `perf-gate.mjs`/`perf-gate-selftest.mjs` (25/25
  checks, opt-in comparator; not in `make check`/hooks). 082 will recapture
  clean/reachable artifacts and extend provenance selftest checks; 086 will
  touch bench docs/artifacts for launcher/init.
- **418d18ff6 heavy lock:** `bin/with-heavy-lock` uses `flock` on
  `$git-common-dir/trich-heavy-gate.lock` (override `TRICH_HEAVY_LOCK`), sets
  `TRICH_HEAVY_LOCK_HELD=1` for nested calls; wired into full host runner (not
  `--list`/`--only`), `logic-go/test.sh`, `m5/check.mjs`,
  `bench/build-loop.mjs`, `bench/test-suite-capture.mjs`. Concurrent full
  suites across worktrees/containers serialize; focused host runs stay
  lock-free. Any parallel mode must run inside one outer lock, propagate the
  env var, avoid nested deadlock, and stay within the 3-job host-load/memory
  budget (note new 8g default Code container cap; do not multiply heavy
  Westons/services unbounded).
- 087 (queued prompt-editor tests) and merged 075 path-policy add/changed host
  tests; slowest suite length will move—measure fresh before/after.
- The old card text ("m5/check ~84 s", "52 stages", "no recorded baseline")
  was stale; this refreshed card replaces it. No queued/duplicate card covers
  this phase split (088 is the deep runtime phase).

## Requirements

- **Fresh clean baseline + timing schema (coordinate 082/086):**
  - Re-measure on current clean main under the heavy lock, recording
    loadavg start/end and exact commands; if 082 has already recaptured clean
    reachable `test-suite-current.json`/`host-tests-current.json`, build on it
    rather than duplicating provenance work.
  - Extend `test-suite-capture.mjs`/`test-suite-current.json` and `perf-gate`
    schema additively to record per-stage timings for **top-level host scripts
    individually**, **logic-go 54 stages** (optional timing JSON/summary from
    `test.sh`), and **m5/check 12 stages** (including skipped stages), plus
    host feature per-script JSON already produced. Keep old fields/results
    compatible, path/token-free, deterministic, and document schema/commands.
  - Report slowest scripts/stages, counts unchanged, and load context; keep
    existing historical artifacts untouched; new artifact must be clean and
    path-free (coordinate 082 reachability rules).
- **Deduplicate baseline capture vs routine gate:**
  - Stop `test-suite-capture.mjs` from needlessly re-running full host + full
    logic-go after `m5/check` already runs them: either derive individual
    suite metrics from per-stage timings captured inside `m5/check`/runner
    (preferred), or add explicit documented modes (e.g. routine gate capture
    vs isolated per-suite baseline), with routine full capture materially
    shorter than ~19 min. Keep ability to get isolated suite timing numbers
    for regression analysis without silently changing schema meaning.
- **Low-risk orchestration/parallelization (this phase):**
  - Bring the four top-level host scripts (`test-clipboard.sh`,
    `test-saveas.sh`, `test-editops.sh`, `test-keys.sh`) into the
    timed/timeout/JSON/parallel runner (or equivalent wrapper metadata) while
    preserving standalone execution and `make check` full coverage. Verify
    temp/runtime/socket/PID/Weston isolation; full `make check` still runs
    every assertion; no accidental skip under `--fast`/`--jobs`.
  - Make full host `make check` support bounded `--jobs 2|3`/env
    (`HOST_TEST_JOBS`/`TRICH_HOST_TEST_JOBS`, default documented; keep default
    safe and measure both default and parallel) inside the single outer heavy
    lock; longest-first scheduling is optional if it cuts wall time; mark
    unsafe scripts `# serial: 1` with reason; report exact selected/skipped
    counts and deterministic failure attribution.
  - Add optional timing JSON/summary to `logic-go/test.sh` (no stage
    parallelization in 033—088 owns deep concurrency/readiness changes); keep
    pass/fail output and all 54 stages unchanged.
  - Add `m5/check.mjs` per-stage timing output and safe orchestration
    improvements (e.g. elapsed fields, schedule/avoid redundant setup where
    independent), preserving stage set/order semantics and all skip flags;
    do not parallelize unsafe stages; logic-go/host nested runs must inherit
    `TRICH_HEAVY_LOCK_HELD=1` and not re-lock/deadlock.
- **Regression budget + fast/full worker matrix:**
  - Use existing `perf-gate.mjs` test-suite comparison (and update
    `perf-gate-selftest.mjs` coverage) with a fresh clean baseline and a
    generous, environment-overridable full-gate/script regression budget
    (fail only on gross regression; report lock-wait vs run duration where
    possible). Keep it opt-in—do not add tight wall-clock pass/fail assertions
    to default `make check`/hooks.
  - Document exact fast worker subset (`--fast`, `--only`, mapped scripts) vs
    full lead gate commands and expected skips; measure the representative
    fast subset and enforce/record the phase-1 targets above (full ≤300 s
    median, fast subset ≤60–90 s, capture dedup) with generous env-overridable
    `perf-gate` budget; include the lead/merge-gate runbook so the budget is
    actually run (opt-in to default `make check`, not absent from process).
  - Update `host-wayland/README.md`, `logic-go/README.md`, `m5/README.md`,
    `bench/README.md` (and minimal `todo/README.md` pattern wording if
    needed) with commands, lock semantics, timing JSON paths and what remains
    for 088 (shared Weston, sleeps, logic-go parallel, flakes) and phase-3
    cards 089-091 (persistent host fixtures, in-process logic-go conversion,
    tiered 30 s fast gate).
- Preserve security/cleanup/token/non-leak behavior; use temp dirs only;
  verify no stray weston/service/temp dirs/processes after runs. Do not change
  production source or canonical fixture assertions; test-only robustness
  fixes only if required to integrate a script.

## Acceptance

- Before/after timing table on clean current main under heavy lock with load
  context: full host check default + documented bounded parallel jobs,
  top-level scripts integrated, `logic-go/test.sh` per-stage timing, `m5/check`
  per-stage timing, routine capture wall, and fast worker subset. Show
  assertion/test counts and stage counts unchanged (65 host feature scripts +
  4 top-level; 54 logic-go stages; all m5 stages; no accidental skips).
- Full host suite PASS in default mode and once in documented parallel mode;
  `logic-go/test.sh` full PASS with timing summary; `m5/check.mjs` (with
  workflow/oracle as documented) PASS with stage timings; affected stress
  scripts pass as before; no stray processes/files.
- Routine `test-suite-capture` no longer duplicates full host+logic runs (or
  explicit modes are documented and default materially shorter); new timing
  schema/artifacts path/token-free, clean/reachable per 082/043 rules;
  `perf-gate.mjs` baseline-vs-self / selftest PASS including new fields;
  generous regression budget documented and opt-in; no tight wall assertions
  in default checks/hooks. Report progress against phase-1 targets (full
  ≤300 s, fast ≤60–90 s, capture dedup) and list remaining bottlenecks for
  088/089-091 if not yet met.
- `bash -n`/`sh -n` on touched scripts; `node --check` on touched JS; relevant
  host/logic/bench checks pass; report branch/hash, files, exact
  commands/measurements, lock/load observations, and residual deep work left
  to 088.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-033"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-033-test-orchestration "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 033 merged alongside 082; later bench/provenance work serializes with queued
  086 and prompt tests with queued 087; 033 landed before active 088. Do not
  change production behavior or assertions; do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact timings/tests, and residual risks
  to the lead.
