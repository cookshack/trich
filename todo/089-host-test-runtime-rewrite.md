# 089 — Host test runtime rewrite: persistent fixtures/in-process coverage and slow-script split

Status: done: merged `9c06aa535` (rebased onto main; 9 commits incl fast script-step render, C ppm-check, in-process host unit harness 78 checks, persistent fixture self-check, parallel auto-jobs, editops split + cleanup fix, TEST-COVERAGE matrix/README). Rebased lead gate full host PASS 73/73 in 32.7s (`jobs=8`, 0 skipped/not_run), worker fast 65/65 12.64s (3 explicit `# fast: 0` skips 077/078/101); docs integrated; 091 can add host tiers now)
Priority: p1 (owner wants push toward ~30 s fast gate/incredible test speed; host suite is ~338 s of full gate)
Area: host-wayland test runtime / persistent Weston/host/service fixtures / in-process host tests / slow-script split
Verified against: main `43953c0c6` (2026-12-23; 033/082/088/083/084 merged; 085 merged `fdbc7a512`; 094 active; 089/090 ready; includes 075 path policy baseline, 043 baseline, 418d18ff6 heavy lock, 057 build-loop)
Touches: `host-wayland/{tests/run.sh,tests/lib.sh,tests/[0-9]*.sh,test-clipboard.sh,test-saveas.sh,test-editops.sh,test-keys.sh,test-headless.sh,test-shell-compile.sh,test-keys.sh,Makefile,README.md}`, new host test harness/unit-test sources under `host-wayland/{tests,test_*.c?}` or equivalent C test binary targets (coordinate `host-wayland/Makefile`), timing docs/JSON additive with 033/082/091. No production host behavior/canonical output changes except test-only robustness fixes; no launcher/init/bin production files, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none (088 `de22e2685` provides the baseline: runner/JSON/selection/lock semantics, sleep/Weston findings).
**Hard file conflicts:** host test files/README/Makefile overlap active 048 WIP host code-new mount checklist/tests (`129-code-mounts.sh`, `101-messages.sh`, host README) and queued 087 prompt tests (shared host tests; land 087 first or split file ownership). Wait for 048/087 or split explicit files; 091 consumes this runner and owns tiering/fast gate/bench budget only after 089/090.
**Doc-only coordination:** timing schema/results and bench docs with 091/093 — not a launch blocker; lead integrates shared docs. Merged 033/082/086/093 bench/provenance wording is coordination only. Preserve 033 timing schema, 043 comparator, 057 provenance, 418d18ff6 heavy-lock/nested semantics.

## Goal

Collapse the host test suite (~338 s full equivalent, 65 feature scripts + 4
top-level scripts) so host coverage is fast enough for a 30 s fast gate and a
full gate target: eliminate per-script Weston/host/service startup churn,
replace pure-logic host tests with in-process/direct C/Go tests where safe,
use a persistent shared fixture/harness for real-Wayland E2E coverage, and
split slow scripts (`test-editops.sh` ~47 s) so no single critical path
dominates. Preserve every assertion and canonical pixel/scenario check in the
full tier; report coverage mapping.

## Current state (do not redo; refresh from 033/088 measurements)

- 043 baseline: host feature scripts 65 = 268.314 s script sum (+~1.2 s runner);
  top-level scripts 69.938 s (`test-editops.sh` 47.167, `test-keys.sh` 12.676,
  `test-saveas.sh` 5.227, `test-clipboard.sh` 4.868); host full-check
  equivalent **338.252 s (~5m38s)**. Slowest features: `078` ~14.6 s,
  `111` ~10.1 s, `080` ~9.6 s, `101` ~9.5 s.
- Each script sources `tests/lib.sh`, which starts its own headless Weston
  (`setsid weston --backend=headless...`), waits/polls for the socket, uses
  its own temp/runtime dir/service/host, and cleanup kills Weston/children
  with 0.1 s polling. Static scan found ~138 `sleep` calls totaling ~43.4 s
  nominal per full pass (upper bound; conditional/cleanup loops add polling).
- Host tests are primarily shell scripts driving compiled `trich-host` over
  headless Weston with deterministic `.scn` scenarios/event files and PPM
  pixel checks; many assertions exercise host render/cache/input/prompt/
  special-view logic but are executed only via full host process+Weston
  startup. PPM pixel loops run in embedded Node heredocs.
- 033 (merged `2656c26d3`) integrates top-level scripts into timed runner and
  adds wall_ms/JSON/lock docs; 088 (merged `de22e2685`) delivered initial shared
  Weston/setup reuse, sleep removal, slow-script/flake work and wall/CPU/wait/
  startup breakdown. Use their results and don't duplicate; 089 is the deeper
  persistent-fixture/in-process rewrite needed to approach 30 s.
- 075 path policy is baseline; 087 prompt-editor tests may add/modify host
  tests; runner `--fast` currently skips `077`/`078`, `# serial: 1` supported;
  full suite must still run all assertions. 8-vCPU shared host/16 GB, 8g
  default Code container cap, heavy lock serializes full suites.

## Requirements

- **Measure/classify first:** use 033/088 per-script wall/CPU plus startup/
  sleep counts; classify each host test/assertion group as:
  1. pure host logic/model/input/render/cache/parser checks that can run
     **in-process/direct C (or Go) unit tests** without Weston or spawning
     trich-host per script;
  2. real-Wayland host E2E scenarios that need a display/host process;
  3. heavy stress/soak tests (candidate for explicit full/soak tier with lead
     approval if not needed in fast gate).
  Produce a coverage matrix mapping every existing assertion/script to its
  new fast/full location so nothing is silently dropped; full tier must cover
  all current checks.
- **In-process/direct host test harness:**
  - Add a reusable C/Go test harness/binary (built by host-wayland Makefile or
    test-only target) that links/executes host logic modules directly where
    possible (renderer/cache/input queue/prompts/commands/special views/
    platform-independent helpers) with in-memory/temp fixtures and no Weston
    startup per case; preserve canonical expected outputs/assertions. If a
    module cannot be tested without the full host loop, document why and keep
    it in E2E.
  - Keep a focused real-Wayland E2E set covering display connect, rendering,
    input/pointer/key flow, PPM/canonical frame checks, prompt/special views,
    and integration boundaries; avoid duplicating every micro-assertion
    through the full process when in-process coverage is equivalent.
- **Persistent host/Weston/service fixture for E2E:**
  - Instead of one Weston+service+temp per script, run a persistent headless
    Weston per worker/shard and a reusable host/service fixture that can reset
    per-scenario state (fresh temp work/runtime/profile/socket/restore files
    as required), restart host only when semantics require it, and isolate
    client/test state. Prove cleanup/failure recovery/no cross-test leakage
    and canonical pixel/scenario parity; retain private-Weston fallback for
    tests that genuinely require separate display/server lifecycle.
  - Keep robust `# serial: 1` support and bounded timeouts; no stray Weston/
    service/temp processes after failures; handle shared-host load gracefully.
- **Slow-script split/parallelism:**
  - Split `test-editops.sh` (~47 s) and any other >~5–10 s serial critical path
    into independently scheduled script groups/runner cases with clear
    failure attribution and no assertion loss; parallelize safe groups across
    runner jobs; reduce redundant startup/sleep/PPM/subprocess overhead.
  - Optimize repeated PPM/pixel helpers (e.g. native/compiled or single
    batched parsing) only with exact parity; avoid repeated frame dumps if
    one scenario covers same assertion.
- **Runner/parallel/lock/timing integration:**
  - Integrate new harness/cases into `tests/run.sh`/`make check`/`--fast`/
    `--only`/JSON/timing (additive to 033 schema); bounded sharding/jobs for
    8-vCPU/load budget; preserve 418d heavy-lock outer/nested behavior (no
    nested re-lock/deadlock; focused fast tier policy coordinate 091).
  - Targets to report (not default tight gates): full host equivalent
    **≤45–60 s** (stretch lower) and fast host subset **≤10–15 s** on the dev
    container; if unmet, report exact remaining slow cases/startup costs and
    hand to 091/next phase. Keep full coverage/no skipped assertions.
- **Docs/tests:** update host-wayland README/tests docs with harness usage,
  fast/full coverage matrix, persistent fixture lifecycle/lock rules, timing
  commands and baseline; add focused harness self-checks; verify all script
  syntax/build checks. No production behavior changes except test-only
  robustness; no token/path leaks; tests use temp dirs.

## Acceptance

- Coverage matrix shows every current host assertion/script preserved in
  full tier; counts unchanged/mapped with no accidental skips; fast tier
  documented and representative.
- Before/after measurements under load context: per-script/new-case wall/CPU,
  max RSS, Weston/host/service process starts, sleep/wait total, full host
  suite default/sharded, fast host subset; report progress vs ≤45–60 s full /
  ≤10–15 s fast targets and remaining critical paths.
- Full host suite PASS (all assertions/canonical PPM/scenario checks) in
  normal and documented sharded/parallel modes; E2E fixture failure/cleanup
  tests PASS with no stray processes; `--fast`/`--only` selection exact;
  no flakes introduced (repeat stress/affected cases).
- Timing JSON/paths/token-free, additive schema compatible with 033/043/082;
  `node --check`/`bash -n`/`sh -n`/C build checks pass; docs updated; report
  branch/hash/files/commands/results/residual costs to lead.
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init/profile, or
  production behavior changes; commit trich-only with task id in commit
  message.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-089"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-089-host-test-runtime "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 088 merged at `de22e2685` (033/088 baseline, runner/sleep/startup findings);
  sync main and serialize host test/README/Makefile edits with queued 087 prompt
  tests, 090/091 and all host cards; coordinate bench/results/timing schema with
  merged 033/082/088/086 `148865b85` and queued 091/093 (092 done via 086);
  085 merged `fdbc7a512`/active 094 Go work is disjoint from host tests;
  serialize active 048 WIP `ff00a4f70` host tests/README/service-client and host cards
  only where shared files overlap.
  Do not edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.
- Commit trich-only changes with task id in commit message; report
  branch/hash/files, exact commands/measurements, coverage matrix and
  residual risks to lead.
