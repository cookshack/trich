# 113 — Direct host/logic runner concurrency defaults and timing-flake policy

Status: done 2026-12-25 — merged `bb5e1c0` (rebased `9709ea3`/`8c533e3`/`033c23b`/`e6cb7fd` onto `2af0915`): host direct default jobs min(nproc,4), logic default jobs 3, explicit reported retry policy default 2 for host 088/113/118 and logic 17/25/53/54/60 with timeouts never retried and deterministic failures still failing, stderr `RETRY` + JSON `attempts`/`retries`/`retried`/`first_attempt` + preserved attempt logs, no assertions/bounds removed, coverage/selftest unchanged. Worker evidence: test-coverage PASS, test-gate-selftest 15/0, synthetic retry pass/fail/disabled/timeout selftests, real full logic 61/61 (stage 60 retried once PASS), direct host default 129/129 PASS 130s retried=0, focused retry evidence; lead post-rebase syntax/coverage/selftest PASS and canonical rebuilt fresh. Residual: bench docs/tiers/retry summary additive gate JSON metadata not edited (suggestions in worker notes; 112 recapture pending); ambient shared-load raw suite failures recorded honestly; host 187 cleanup race under full gate outside retry list.
Priority: p1
Area: test reliability / direct runner defaults / timing-sensitive flakes /
worker runbook
Verified against: main `10090d0` (2026-12-25; planner sync #80; 107 done `0221e7e`; in flight 113/155/156/157; owner-feedback 161-168 ready; includes merged 129/154/160 bases)
Touches: `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`,
`logic-go/{test.sh,README.md}`, `bench/{README.md,TEST-TIERS.md,timing wording}`;
optional `m5/check.mjs` only if a verified orchestration bug.
No production behavior changes, no deleting assertions, no loosening timing
bounds or silently hiding failed stages.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live; this card edits `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`, `logic-go/{test.sh,README.md}`, and `bench/{README.md,TEST-TIERS.md}` timing wording; optional `m5/check.mjs` only for a verified orchestration bug. Live **155/156/157** production files are disjoint; merged **107** (`0221e7e`) is preserve-only baseline; coordinate only README/test-numbering/timing/bench docs with their merges (lead integrates docs; never a launch blocker). **Split required:** none live. **Doc-only coordination:** host/logic/bench READMEs, timing/bench docs, test numbering; lead integrates wording/counts. **Parallel-safe with:** **155**, **156**, **157** (production files disjoint; docs/timing coordination only); merged **107** baseline preserve-only. Preserve all assertions/timing bounds/coverage; do not delete tests or silently hide failed stages. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
