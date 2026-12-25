# 113 — Direct host/logic runner concurrency defaults and timing-flake policy

Status: queued: ready now — all test-editing/feature cards merged incl 064 `1ae4c41` and 070 `42a7704` (099/101/106/111/116/120/121/125/126/127; 112 phase A/B merged); no active workers; production runner files disjoint; serialize quiet capture/timing docs if lead recaptures 112 again
Priority: p1
Area: test reliability / direct runner defaults / timing-sensitive flakes /
worker runbook
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`,
`logic-go/{test.sh,README.md}`, `bench/{README.md,TEST-TIERS.md,timing wording}`;
optional `m5/check.mjs` only if a verified orchestration bug.
No production behavior changes, no deleting assertions, no loosening timing
bounds or silently hiding failed stages.
Conflicts: **Ready condition met:** all test-editing/feature cards 064 (`1ae4c41`), 070 (`42a7704`), 099/101/106/111/116/120/121/125/126/127 and 112 phases A/B are merged; no active workers. **Hard file conflicts:** none production; this card edits `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`, `logic-go/{test.sh,README.md}`, and `bench/{README.md,TEST-TIERS.md}` timing wording; optional `m5/check.mjs` only for a verified orchestration bug.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** host/logic/bench READMEs, timing/bench docs, test numbering; lead integrates wording/counts (064 added tests163/prof checks/bench top-bench; 070 test164/bench symbol files are baselines). **Parallel-safe with:** **098** (logic service production files), **103/104/105/107/108/109/110/117/119/122** (merged **124** palette/theme baseline (host production files disjoint; README/docs/timing only); serialize only quiet capture/timing docs with any future 112 recapture window. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve all assertions/timing bounds/coverage; do not delete tests or silently hide failed stages. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
