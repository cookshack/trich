# 113 — Direct host/logic runner concurrency defaults and timing-flake policy

Status: queued: ready now — all active host/logic test-editing cards merged (099/101/106/111/116/120/121/125/126/127; 112 phase A/B merged); active 064/070 are bench/docs/polish only; production test-runner files disjoint; serialize quiet capture/timing docs if lead recaptures 112 again
Priority: p1
Area: test reliability / direct runner defaults / timing-sensitive flakes /
worker runbook
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`,
`logic-go/{test.sh,README.md}`, `bench/{README.md,TEST-TIERS.md,timing wording}`;
optional `m5/check.mjs` only if a verified orchestration bug.
No production behavior changes, no deleting assertions, no loosening timing
bounds or silently hiding failed stages.
Conflicts: **Ready condition met:** active test-editing cards 099/101/106/111/116/120/121/125/126/127 and 112 phases A/B are merged; active **064** WIP `f4a9bc4` (tests163 + bin profile checks + bench top-bench/docs; no runner/Makefile/test-headless/logic test.sh edits) and **070** WIP `a0b4963` (test164 + bench symbol harness/results + docs/fixtures; no runner edits; branch tail duplicates 112B commits — integrate only 070 slice) with no production test-runner edits. **Hard file conflicts:** none production; this card edits `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`, `logic-go/{test.sh,README.md}`, and `bench/{README.md,TEST-TIERS.md}` timing wording; optional `m5/check.mjs` only for a verified orchestration bug. **Doc-only coordination:** host/logic/bench READMEs, timing/bench docs, test numbering; lead integrates wording/counts. **Parallel-safe with:** **098** (logic service production files), **103/104/105/107/108/109/110/117/119/122/124** (host production files disjoint; README/docs only), **064/070** (runner production files disjoint; 064 adds tests163/bin profile checks/bench top-bench, 070 test164/symbol bench results; timing/bench docs doc-only coordination); serialize only quiet capture/timing docs with any future 112 recapture window and ensure 070 duplicate 112B tail is not re-integrated. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve all assertions/timing bounds/coverage; do not delete tests or silently hide failed stages. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
