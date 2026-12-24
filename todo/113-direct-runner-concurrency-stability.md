# 113 — Direct host/logic runner concurrency defaults and timing-flake policy

Status: queued: ready after active host/logic test-editing cards merge (do not
edit `logic-go/test.sh` or `host-wayland/tests/*` while they are active).
Priority: p1
Area: test reliability / direct runner defaults / timing-sensitive flakes /
worker runbook
Verified against: main `cc397c19d` (2026-12-24).
Touches: `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`,
`logic-go/{test.sh,README.md}`, `bench/{README.md,TEST-TIERS.md,timing wording}`;
optional `m5/check.mjs` only if a verified orchestration bug.
No production behavior changes, no deleting assertions, no loosening timing
bounds or silently hiding failed stages.
Conflicts: **Ready condition:** active host/logic test-editing cards **099/101/111** (and queued test-editing work) must merge first so runner defaults/flake policy are evaluated against a settled test set; 069 merged, 100/102 merged (stale refs cleared). **Hard file conflicts:** this card edits `host-wayland/{Makefile,test-headless.sh,tests/run.sh}` and `logic-go/{test.sh}`; active **099/101/111** edit host test scripts/logic test.sh or README in different files/sections — **test.sh/test numbering are doc-only coordination per taxonomy**, not hard launch locks; do not change assertion expectations in worker test files, leave shared README docs to lead unless split. Optional m5/check.mjs only for verified orchestration bug; coordinate with 112 capture window. **Doc-only coordination:** host/logic/bench READMEs, timing docs; lead integrates docs. **Parallel-safe with:** none guaranteed while active test-editing cards are merging; after they merge this can run alongside **112**? No — 112 capture requires quiet host and timing docs conflict: serialize 112/113 timing docs/capture or lead integrates wording. Production-disjoint from logic service features/114 samples etc, but 113 should run after active test set settles.

## Current state

- Speed is good when quiet: lead validation runs host full in ~45–77s and
  logic full (59–60 stages) in ~22–27s; focused script checks ~2s.
- Direct `make -C host-wayland check` defaults to auto runner jobs
  `min(nproc,8)` (jobs=8 here) and repeatedly flakes on timing-sensitive host
  scripts under load: `088-man.sh` (`pending=1`), `113-render-hotpath`
  transitions, `118-input-pipeline` timing; `jobs=4`/focused reruns pass.
- Direct `make -C logic-go test` defaults to `TRICH_LOGIC_TEST_JOBS=6`
  (`test.sh --jobs 6`) and flakes on load-sensitive stages under concurrent
  work: stage 17 hardening, stage 25 Dir watcher scope, stage 53 service
  responsiveness, stage 54/60 provider/LSP timing; `jobs=2/3` reruns pass.
- `test-gate --fast/--full` uses bounded explicit jobs (fast host5/logic3, full
  host4/logic3) and is more stable, but still can hit m5-perf warm max/median
  or stage timing when other workers run heavy gates simultaneously.
- These flakes cause repeated reruns and muddy timing baselines; they are not
  currently handled systematically.

## Requirements

- Reproduce and record baseline failure rates for direct `make check` and
  `make test` on a quiet host vs under controlled sibling load (e.g. 2
  concurrent light test jobs), with exact commands/logs and no hidden retries.
- Choose and implement a safe policy without weakening individual assertions:
  - make runner-native direct defaults conservative enough to avoid the known
    timing flakes (e.g. host auto jobs <=4 or documented env default, logic
    default jobs 2–4) while preserving explicit overrides and `--fast`/`--full`
    behavior;
  - or add a documented deterministic retry policy only for identified
    timing-sensitive stages, with retries reported and failed-first-run
    evidence retained; never silently convert failure to pass;
  - ensure full coverage/counts and test-gate coverage parity remain unchanged;
    update worker/lead runbook and test-tier docs to say which command/jobs to
    use under load.
- Verify focused reproducer scripts and full suites repeatedly (warm/cold where
  relevant), both quiet and under load; confirm `test-gate --fast/--full`,
  coverage, selftests and provenance still pass once 112 recaptures baselines.

## Acceptance

- Documented before/after failure-rate evidence and chosen defaults/retry
  policy; no assertions removed and no timing budgets relaxed.
- Repeated direct full host/logic runs pass without silent retry masking; if a
  retry is used, logs/JSON expose first failure and retry count/outcome.
- `test-coverage.mjs`, `test-gate-selftest.mjs`, `perf-gate-selftest.mjs`, and
  test-gate fast/full remain green with unchanged selective coverage counts.
