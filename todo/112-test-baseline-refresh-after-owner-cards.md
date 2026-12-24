# 112 — Refresh committed test-gate/bench baselines and provenance after the 034–111 test additions

Status: queued: in-flight worker observed — branch `agent/trich-todo-112-prep` has WIP `54cb149` (phase A host tier manifest refresh for 144-155 and logic stage 55, not yet merged into main); other worktrees are prunable. Lead should integrate this branch/clear its edits before starting another 112 capture; no active planner changes to bench/test-tier files.
Priority: p1
Area: test baseline / forward perf artifacts / provenance / coverage parity / timing docs
Verified against: main `386633a` (2026-12-24; 106 fixture timing/restore compatibility fixes on main; active 112 branch `agent/trich-todo-112-prep` WIP `54cb149` phase A; main includes 099/101/111/114/115/063/123 and earlier WIP 116/120/121/122/124/106/108/113)
Touches: `bench/results/*current*.json`,
`bench/{README.md,LATENCY.md,test-tiers.json,TEST-TIERS.md,test-tier-config.mjs,test-gate.mjs,test-gate-selftest.mjs,check-perf-provenance.mjs}`,
`logic-go/README.md` only for current count/timing wording, optional
`m4/combined-host.sh` / `m5/workflow-host.sh` only if another stale
post-area-tab assertion surfaces during recapture. No production source edits
and no assertion weakening.
Conflicts: **Timing dependency (ready gate, not stale active code lock):** recapture must run on a quiet host; active owner test additions **099/101/111** (and queued test-editing cards until merged) will still change coverage counts/timings. Do not run concurrent capture with worker test/build load (observed m5-perf warm max 31–39 ms, logic stage 17/53/60 timeouts). **Hard file conflicts:** none with production code; this card edits bench/results/test-tiers/test-gate/check-perf-provenance and optional m4/m5 stale assertion fixes only; active **099/101/111** edit host tests/logic test.sh/README (test hunk/doc-only coordination; wait for them to merge before refreshing manifest count). **Doc-only coordination:** `bench/{README,LATENCY}.md`, `logic-go/README.md`, test-tier docs/counts; lead integrates docs. **Parallel-safe with:** none during capture; planning/read-only audit can run, but launch refresh only in a quiet window after active test-editing cards merge (including 104/109/110/114/115/116/117/118/119 when landed).

## Current state

- Coverage manifest is current for main `89dddfcc2`: host 78/86 (81 feature + 5
  top-level), logic 27/60, m5 4/11 → 157 full / 109 fast; `test-coverage` and
  `test-gate-selftest` PASS. Active owner cards 099/100/102/etc. may change
  these counts and require another refresh.
- Committed forward artifacts are still the old clean capture at
  `e828ff0e2` (2026-12-23 14:40). On current main:
  - `check-perf-provenance.mjs` fails all 7 measured-harness checks (plus stale
    fast/full selected counts when checked against the new manifest);
  - `check-build-provenance.mjs` fails `build-loop-current.json` and
    `build-loop-032.json` measured bench/build code;
  - `perf-gate-selftest.mjs` fails its 2 committed-provenance subtests.
- Harness/test fixes already merged while preparing this recapture:
  - `06921e18a`: dynamic logic stage count in `test-suite-capture.mjs`; m4/m5
    integration scripts updated for area-tab layouts (`restore tabs/split
    layout`, dynamic `pane-N` focus/active-pane checks).
  - `38b6342ef`: `build-loop.mjs` temp snapshot mirrors repo root
    `package.json` for host `../../package.json` version-header dependency.
- Capture caveats learned on this host: `m5-perf` warm max/median is
  CPU-affinity/load sensitive (use `TRICH_M5_PERF_AFFINITY=0,4` or a quiet
  window); latency capture leaks headless Weston processes under its temp path
  and they must be cleaned before build-loop/gates; build-loop's 2000 ms host
  gate may need `taskset -c 0,4` on an ~800 MHz shared host and records no
  affinity field.

## Requirements

- After active owner cards merge, refresh the manifest/test-tier counts and
  rerun `test-coverage.mjs` + `test-gate-selftest.mjs`.
- Capture all seven forward artifacts clean at one clean reachable commit
  (write outputs to `/tmp/opencode` first; copy only after every clean-tree
  capture):
  - routine `test-suite-capture.mjs --host-jobs 2` with
    `TRICH_M5_PERF_AFFINITY=0,4` (host 86/current, logic all stages, m5/check all
    stages PASS, no failures);
  - `latency.mjs baseline --repeat 2 --digest ...` (23/23 ×2 PASS) then clean
    any leaked westons;
  - `build-loop.mjs --json ...` PASS (pinned if needed for host gate);
  - `test-gate.mjs --fast` and `--full` (full with
    `TRICH_M5_PERF_AFFINITY=0,4`) both PASS with coverage parity and zero
    failures.
- Copy artifacts into `bench/results/`, update README/LATENCY
  current capture numbers/commit references (leave historical captures marked
  historical), and verify:
  - `check-perf-provenance.mjs` PASS
  - `check-build-provenance.mjs` PASS
  - `check-launcher-provenance.mjs` PASS
  - `perf-gate-selftest.mjs` 51/51 PASS
  - `perf-gate.mjs` self-comparison for fast and full baselines PASS
- Do not silently replace/weaken budgets or skip failing stages; if a real
  stage assertion fails, fix the test/contract with evidence first.

## Acceptance

- All seven committed forward artifacts record one clean reachable `gitHead`
  with `gitStatus=clean` and valid loadavg; current harness files match that
  commit.
- All provenance/build/launcher/coverage/selftest/gate checks above PASS on
  main; docs describe the exact capture commit/numbers and any environment pin.
