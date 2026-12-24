# 082 — Perf artifacts: recapture latency and pin all forward results to reachable green-main commits

Status: done: merged `b6de3f95b` (recaptured forward perf artifacts at clean reachable `ef5dd87d3`, added `check-perf-provenance.mjs` + 28-check reachability/negative selftest and path sanitization/docs; 033 follow-up `2656c26d3` aligned bench README selftest count after merged 082+033 checks)
Priority: p2
Area: performance artifacts / artifact provenance / reproducible recapture / selftest
Verified against: main `43953c0c6` (2026-12-23; merged 033+082+088; 075 merged; 083 merged `2734c95ec`; 084 merged `6a9050315`; 089/090 ready; includes 043/056/057 and 418d18ff6 heavy lock)
Touches: `bench/{README.md,LATENCY.md,perf-gate.mjs,perf-gate-selftest.mjs,test-suite-capture.mjs,check-perf-provenance.mjs}`, `bench/results/*`, and a provenance validation check/doc. Build on merged 057's `bench/{build-loop.mjs,build-loop-current.json,check-build-provenance.mjs}`. No host-wayland or logic-go production source changes.
Conflicts: done; 082 merged `b6de3f95b`, and 033 merged `2656c26d3` with the final bench README count alignment. Preserve 057 build-loop anchor/root reporting/reachable pins, `check-build-provenance.mjs`, 043 comparator hardening/CLI, 056 launcher provenance, and 418d18ff6 shared heavy lock. Later bench card 086 serializes bench/results/docs/provenance with merged 082/033 and active/future bench work. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make every committed forward perf artifact trace to a clean checkout at an
actual merged commit reachable from `main`, and actually recapture the latency
forward baseline on green main as todo 043 required. Extend provenance
validation so unreachable pre-rebase worker hashes cannot pass again.

## Current state (found reviewing todo 043 on `0c456aa2d`)

- Todo 043 regenerated host/m5/test-suite and build-loop artifacts on a clean
  checkout, but their `meta.gitHead` values are pre-rebase topic-branch commits:
  `8c62021c0e7a848453026d58d4957884f2c56000` (host-tests/m5-perf/test-suite)
  and `820f8bc7abb494ae05b5631ff8388c31608145d5` (build-loop). Neither is an
  ancestor of `main` (`git merge-base --is-ancestor` fails), so a fresh
  main clone does not contain the recorded revision. `LATENCY.md` admits they
  are "pre-rebase topic branch" hashes; this does not satisfy 043's
  requirement/acceptance to record clean `gitHead`/`gitStatus` and exact merged
  commit provenance.
- `results/latency-current.json` was **not recaptured** in 043. It remains the
  todo 028 capture at `61ebd84fa53fceb4a445971dd85d0045afbf3880` (timestamp
  2026-12-22T08:46Z, loadavg start `4.69/31.28/22.60` → end
  `3.13/25.26/21.14`), with only `meta.harnessArgs` output path sanitized to
  `<json>`. Todo 043's requirement explicitly said to regenerate all forward
  artifacts on a clean, built green-main checkout (including
  `latency-current.json`), and the acceptance says all regenerated result JSONs
  are committed; the docs disclose the skip but the old baseline is still the
  committed forward latency gate.
- `perf-gate-selftest.mjs`'s "committed forward artifacts record clean
  commit/status/load provenance" check only tests that `meta.gitHead` matches
  a 40-hex regex, `meta.gitStatus == "clean"`, and loadavg arrays exist. It
  does not check that the recorded commit is reachable from `main`/HEAD or that
  the measured tree matches it, so the two unreachable hashes pass 25/25.
- `results/build-loop-current.json` `commands.host_compile` still embeds
  absolute system include paths (`-I/usr/include/freetype2`, etc.). Audit all
  committed artifacts for unnecessary absolute paths/toolchain paths and
  sanitize where avoidable.
- Todo 057 has merged (`92c7ad5fb`): build-loop artifacts now record clean
  reachable commit `d7346ba32` and pass `check-build-provenance.mjs`; preserve
  that work and 418d18ff6's shared heavy lock rather than duplicating it.
  Remaining below: latency/host-tests/test-suite/m5-perf provenance and the
  selftest reachability/negative check. Other 043 hardening (schema checks,
  missing compat fields, test-suite failures, D12 gate pass→fail, helper,
  selftest) looks good and should be preserved.

## Requirements

- Recapture `results/latency-current.json` on a clean, built green-main
  checkout using the documented headless latency command (`latency.mjs baseline
  --repeat 2`, all 23 scenarios, default 2000×1200@2, loadavg start/end,
  geometry, `headlessWeston: 1`). Do not reuse the old 028 numbers under a new
  hash; report honest new numbers and update `LATENCY.md`/`README.md` tables
  and prose. Keep `meta.harnessArgs` output paths sanitized (no `/tmp`,
  `/home`, repo/worktree paths).
- For `host-tests-current.json`, `test-suite-current.json`, and
  `m5-perf-current.json`, recapture or re-provenance them from a clean checkout
  at an actual merged commit reachable from `main` with clean `gitStatus` and
  loadavg start/end, using the committed `test-suite-capture.mjs`/runner
  commands. Do not merely rewrite `meta.gitHead` while keeping measurements
  from a different tree; if exact rerun timings differ, keep the new numbers
  honestly and update docs. A self-referential commit cannot contain its own
  hash, so capture at an existing reachable merged `main` commit containing the
  measured bench/test code and document that exact tested revision (as 056 did
  for launcher artifacts).
- Build on merged 057 (`92c7ad5fb`): preserve its root-service timing/anchor
  decision and `check-build-provenance.mjs`, extend/reuse provenance validation
  rather than duplicating it, and keep the committed build-loop artifact
  meeting the same reachable-commit/clean/path-free requirements (also preserve
  418d18ff6's shared heavy lock).
- Extend `perf-gate-selftest.mjs` (or wire the committed provenance check into
  the selftest) so committed artifacts must record a commit reachable from
  `main` (e.g. `git merge-base --is-ancestor <meta.gitHead> main` in the repo),
  clean status, and loadavg; add a negative test proving an unreachable/
  fabricated hash fails. Update the selftest count/docs.
- Audit every committed result JSON for absolute paths (including `/usr/...`
  compiler include flags in build-loop commands where avoidable), tokens, and
  typed fixture text; sanitize or document why a remaining path is unavoidable
  and include it in the path-free selftest check.
- Preserve 043's structural-first comparator hardening, thresholds/env
  overrides, D12 gate pass→fail failure, and non-integration with
  `make check`/hooks. Update `README.md`/`LATENCY.md` with exact commands that
  produced the committed JSON and reachable commit hashes.

## Acceptance

- `git merge-base --is-ancestor <meta.gitHead> main` succeeds for every
  committed forward artifact (`latency-current`, `build-loop-current`,
  `host-tests-current`, `test-suite-current`, `m5-perf-current`), with
  `meta.gitStatus == "clean"`, loadavg start/end, and no unreachable pre-rebase
  hash references left in bench docs.
- Latency artifact is a fresh green-main headless capture (23/23 scenarios ×2)
  with honest updated tables/README; host/m5/test-suite artifacts are captured
  at a reachable committed tree with honest numbers and exact commands.
- `node bench/perf-gate-selftest.mjs` PASS including new
  reachability/negative coverage; `perf-gate.mjs` baseline-vs-self PASS for
  latency, build-loop, host-tests, and test-suite; `node --check` on touched
  bench helpers/scripts passes.
- Committed results/docs remain path/token/typed-text free (or remaining
  unavoidable path documented and covered); 056 launcher provenance, 057
  build-loop decision/check, and 043 comparator hardening preserved.
- Report branch/hash, files changed, exact recapture commands/results, new
  selftest count/checks, and any residual limitations (real-display seat,
  shared-host load). No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-082"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-082-perf-provenance "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Todo 057 has landed (`92c7ad5fb`); build on its
  `check-build-provenance.mjs`/build-loop changes and preserve 418d18ff6's
  shared heavy lock; serialize any overlapping bench edits with later card 086.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, new selftest count, and residual
  risks to the lead.
