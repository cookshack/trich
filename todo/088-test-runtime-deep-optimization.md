# 088 — Test runtime phase 2: logic-go stage concurrency, shared Weston/setup reuse, sleep removal, and flake fixes

Status: done: merged `de22e2685` (phase 2 complete: bounded logic-go stage concurrency 54/54 PASS at jobs=3 46s vs serial 76s warm / 107s cold; host shared runner Weston + parallel top-level modes 69/69 PASS at jobs=3 122s vs default 295s; 078 serial-tagged + 118 churn barrier repeated 3/3 serial+parallel; fast subset 63 selected+2 explicit skips; shellcheck/static PASS; m5/check 10/11 with only existing marginal m5-perf warm first-frame budget flake in this container; before/after vs 033 baseline recorded; remaining fast-subset target and persistent fixture work deferred to 089-091)
Priority: p1 (phase 2; full-gate duration remains dominated by host/logic internals after 033)
Area: test runtime / logic-go + host test internals / flakes / process + Weston startup churn
Verified against: main `43953c0c6` (2026-12-23; 075/033/082 merged and 088 done `de22e2685`; 083 merged `2734c95ec`; 084 merged `6a9050315`; 089/090 ready; 092 done via merged 086 `148865b85`; includes 043 baseline and 418d18ff6 heavy lock)
Touches: `host-wayland/{tests/run.sh,tests/lib.sh,tests/[0-9]*.sh,test-clipboard.sh,test-saveas.sh,test-editops.sh,test-keys.sh,test-headless.sh,Makefile,README.md}`, `logic-go/{test.sh,*-check.mjs,README.md}` (test orchestration/robustness only; production source only for confirmed test-only bug fixes), `m5/{check.mjs,README.md}` bounded nested defaults/timing hook only if 033 leaves shared setup/timing gaps (coordinate 092). No launcher/bench production changes; timing artifact/doc updates coordinate merged 033/082/086 `148865b85`/queued 093 (092 done via 086). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: 033 merged at `2656c26d3` and 082 merged at `b6de3f95b`; 088 merged `de22e2685` built on 033's runner/timing/lock/capture schema and changed host test runner/lib/top-level scripts + `logic-go/test.sh`/m5 timing docs. Follow-up host/logic test work is queued in 089/090 (serialize with 087 prompt-editor tests and all host/logic-go cards touching tests or `test.sh`/`*-check.mjs`); bench/provenance/docs/time-table updates serialize with merged 086 `148865b85`/queued 093 (086 recaptured at clean reachable post-088 `6f1a8fdae` and completed 092). Preserve 033 timing schema, 043 comparator hardening, 057/082 provenance, and 418d18ff6 heavy-lock/nested semantics (`TRICH_HEAVY_LOCK_HELD`, `TRICH_HEAVY_LOCK`). Keep assertion coverage/meaning identical and do not add tight wall-clock gates to default checks/hooks.

## Goal

Attack the remaining per-test runtime and flake sources after 033's
orchestration/timing phase: parallelize safe logic-go stages, reduce host
per-script Weston/service/temp startup churn where isolation can be proven,
replace fixed sleeps with bounded readiness polling, and fix known stress/test
flakes without weakening coverage or canonical fixtures.

Concrete phase-2 targets on the 8-vCPU dev container (measure and report; do
not gate default `make check`): full `m5/check` **≤3–4 min** (from ~595 s),
fast worker subset **≤60 s**, no assertion loss. Leave persistent/in-process
test architecture conversion and a strict 30 s tiered fast gate to phase-3
cards 089-091; report the remaining wall/CPU/startup breakdown so they can
target it.

## Current state (do not redo; 033 merged baseline at `2656c26d3`)

- Baseline (043 green main, provenance cleanup in 082): host features 65
  scripts / 268.314 s script sum (+~1.2 s runner) around ~5m38s full host
  equivalent including top-level scripts; `logic-go/test.sh` 54 stages /
  206.907 s serial; `m5/check.mjs` 594.748 s total; full capture 1,142.941 s
  (duplicate host+logic inside m5/check—033 dedups orchestration/timing).
- Host feature scripts generally each create their own temp/runtime dir,
  headless Weston and Go service; notes mention ~100 fixed `sleep` call sites
  and 37+ Weston startups; top-level scripts add ~70 s (`test-editops.sh`
  ~47 s alone). Slowest feature scripts are ~10–15 s each (`078-m7-tree-sitter`
  ~14.6 s, `111-code-prompt-history` ~10.1 s, `080-m8-feedback-close` ~9.6 s,
  `101-messages` ~9.5 s) so no single script is the whole cost; overhead and
  accumulation dominate.
- Known flakes: `078-m7-tree-sitter.sh` can flake under parallel load; `118`
  input-pipeline flake noted under load in queue history; stress/watcher tests
  use sleeps/readiness waits. `# serial: 1` tagging exists in the host runner;
  `--fast` currently skips `077-m7-windowed.sh` and `078-m7-tree-sitter.sh`.
  033 merged brings top-level scripts into runner/timeout/JSON and supports
  bounded `--jobs 2|3`; it adds logic-go per-stage timing but deliberately
  leaves logic-go stage concurrency and deep host runtime changes to 088.
- Logic-go `test.sh` runs 54 stages sequentially (Go tests + standalone Node
  check scripts/parity checks); many checks spawn their own Go service/temp
  fixtures and socket/runtime dirs. Some stages mutate shared fixtures/order
  and must stay serial; safe stages need per-stage temp dirs/cleanup/attribution
  and shared warm binary/GOCACHE setup.
- Heavy lock (418d18ff6): full heavy runners acquire a single outer `flock`
  (`TRICH_HEAVY_LOCK_HELD=1` inherited by nested calls); parallel jobs inside a
  suite must not re-lock or deadlock, must stay within the 3-job host-load/
  memory budget (8g default Code container cap), and must remain safe under
  shared-host load. 033/082 merged and updated timing/lock details—re-measure
  against 033 output first.
- Merged 075 path-policy tests are baseline; queued 087 prompt-editor tests
  may add/modify host/logic tests; serialize with 087 and avoid broad
  rebases; coordinate edits with active workers/lead.

## Requirements

- **Use 033 baseline + measure the real breakdown:** take 033's escaped
  wall/timing data and before changing strategy measure/report **wall vs CPU
  vs sleep/wait vs subprocess startup vs Weston/service startup/PPM work** for
  host scripts, top-level scripts, logic-go stages, and m5 stages. Static
  hints to verify: host scripts each source `tests/lib.sh` which starts
  headless Weston at setup time; ~138 `sleep` calls sum ~43.4 s nominal per
  full host pass (upper bound; conditional/cleanup loops add polling); ~43
  logic-go check scripts are Node processes spawning Go services; top-level
  `test-editops.sh` alone is ~47 s. Before/after measurements on clean main
  under heavy lock with loadavg context; do not move cost into skipped
  assertions or longer timeouts. Keep all assertions, stage/script counts,
  canonical fixtures, and output checks identical.
- **Fix slow top-level critical paths:** bringing `test-editops.sh` (~47 s),
  `test-keys.sh` (~13 s) and other slow top-level scripts into the runner
  (033) does not make their work faster. Split/parallelize/reduce redundant
  setup and wait overhead inside `test-editops.sh` and the slowest feature
  scripts (`078` ~14.6 s, `111` ~10.1 s, `080` ~9.6 s, `101` ~9.5 s, etc.),
  preserving assertion equivalence and per-script/group timing attribution;
  avoid leaving a single 47 s serialized critical path after jobs>1.
- **Bounded logic-go stage concurrency:**
  - Classify 54 stages into independent/serial; run independent stages with
    bounded jobs (`--jobs`/env, default safe; respect 3-job host-load budget)
    using per-stage temp dirs/runtime/socket/PID isolation and cleanup;
    preserve shared warm build/GOCACHE setup; keep mutating/order-dependent
    stages serial with explicit reasons.
  - Add/keep per-stage wall ms/status/exit in timing JSON/summary (extend 033
    schema additively, coordinate 082/043 comparator compatibility); fail with
    clear stage+log attribution; deterministic pass/fail and no cross-stage
    fixture/socket/token leakage; no stray Go services/temp dirs.
- **Reduce host runtime startup churn safely:**
  - Evaluate reusing a headless Weston per runner job/run (or equivalent
    setup reuse) instead of 37+ per-script Weston startups; prove client
    isolation, cleanup, failure recovery and canonical PPM/behavior parity;
    keep per-script private-Weston fallback if isolation cannot be guaranteed
    under parallel jobs (document why if not adopted). Consider safe shared
    service/fixture setup only where tests are read-only/independent; do not
    introduce cross-script state leakage.
  - Preserve `# serial: 1` handling, timeout/cleanup guarantees, standalone
    script execution, and 033 runner JSON/selection/flags.
- **Remove avoidable fixed sleeps/wait flakes:**
  - Audit ~100 fixed `sleep` sites and replace with bounded readiness
    polling where the condition is observable (service socket/health, Weston
    ready, watcher/async event, file output), preserving deterministic
    timeouts under slow shared hosts; do not paper over real races. Keep
    intentional pacing sleeps if required and document why.
  - Fix `078-m7-tree-sitter.sh` flake via robust wait/resource serialization
    (or explicit `# serial: 1` with reason if genuinely load-bound) and audit
    `118`/other stress scripts for similar contention; repeat evidence serial
    and documented parallel (`--jobs 2|3`), including under the shared heavy
    lock. Preserve `--fast` definition/coverage rules; if skip list changes,
    document and update timing baseline docs (no silent full-run skips).
- **m5/check + lock integration:** only touch `m5/check.mjs`/shared libs if
  needed for test setup reuse/timing; preserve all m5 stage semantics, skip
  flags, and nested lock inheritance; do not parallelize stages that share
  temp dirs/ports/global files; avoid lock wait misattribution in timing.
- **Docs/regression:** update host/logic READMEs (test concurrency, timing
  JSON, serial rules, Weston/setup sharing, fast/full matrix) and timing
  summary/doc as needed; report remaining unavoidable costs and any stage
  still slow. No tight wall-clock gates in default checks/hooks; regression
  budget remains opt-in via 033/perf-gate. No production behavior changes
  except test-only robustness fixes needed to remove races.

## Acceptance

- Before/after timing table under heavy lock with load context: full host
  check default and documented parallel jobs, full logic-go suite serial and
  documented bounded parallel jobs, full `m5/check` if affected, per-stage
  slowest summary, fast subset. Assertion/script/stage counts unchanged (no
  accidental skips; `--fast` list explicit); no canonical fixture changes.
- Full host suite PASS in default and parallel modes (repeat affected
  stress/flaky scripts multiple times serial/parallel); full logic-go suite
  PASS in default and bounded parallel modes with per-stage timing/clear
  failures; `078`/`118` stress reliability evidence; no stray weston/services/
  temp dirs; lock semantics/no deadlock verified.
- Timing JSON/schema additively compatible with 033/043/082 checks; path/
  token-free; relevant `bash -n`/`sh -n`, `node --check`, focused host/logic/
  m5/bench checks PASS; report branch/hash, files, exact commands/results,
  remaining unavoidable runtime costs, and risks to lead.
- Report progress against phase-2 targets (full ≤3–4 min, fast ≤60 s), the
  measured breakdown (wall/CPU/wait/sleep/process/Weston/service) and
  remaining critical paths for phase-3 cards 089-091 (persistent host
  fixtures, logic-go in-process conversion, 30 s fast gate).
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits; no personal init/profile
  access; commit trich-only changes with task id in commit message.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-088"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-088-test-runtime "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 033 merged at `2656c26d3` and 082 merged at `b6de3f95b` (runner/timing/lock/
  capture prerequisites); serialize with queued 087 prompt-editor test files;
  075 is merged (`2241296d3`). Coordinate bench/provenance/schema/docs changes with
  merged 033/082/086 `148865b85` and queued 093 (092 done via 086). Start from 033's measured baseline and leave
  its orchestration/capture schema intact unless an additive field is agreed.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact timings/tests, and residual risks
  to the lead.
