# 043 — Re-baseline perf artifacts on green main, reproducible capture, perf-gate hardening

Status: done: merged `4d3657326` (green host/m5/test-suite artifacts + perf-gate selftest 25/25 + baseline-vs-self PASS for all kinds; latency only path-sanitized, no recapture)
Priority: p2
Area: performance measurement artifacts / regression comparator maintenance
Verified against: main `931e152bc` (2026-12-22; initial review at `71b5ac494`)
Touches: `bench/{README.md,LATENCY.md,BASELINE.md,perf-gate.mjs,perf-gate-selftest.mjs}`,
new small bench helper (e.g. `bench/test-suite-capture.mjs` or additive
`perf-gate`/capture script), `bench/results/*`. No host-wayland or
logic-go production source changes.
Conflicts: bench/docs only; coordinate additively with 029/033 and any later
bench cards. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Replace the todo 028 forward baselines (currently `ok: 0` because main's test
suite is red, assembled by hand across runner segments and a temporary
non-fatal copy of `logic-go/test.sh`) with reproducible committed artifacts on
a green main, and harden `perf-gate.mjs` so every committed baseline passes
against itself and metadata does not leak paths. Depends on 042 making main
green (041 is already satisfied by `0cf3acbf5`; the logic-go suite is green).

## Current state (from todo 028 review, main `71b5ac494`)

- `host-tests-current.json` is a hand-stitched 60-script baseline from three
  runner segments because default `make check` aborts at the first failing
  script; README's single `make check HOST_TEST_JSON=...` command cannot
  reproduce it. `test-suite-current.json` is hand-assembled (`ok: 0`) with no
  committed generator; `logic_go_test_wall_ms` used a temporary modified
  `test.sh` copy; m5 stage failures were recorded by stage name only.
- `perf-gate.mjs --baseline results/test-suite-current.json --current
  results/test-suite-current.json` fails structurally (`suite_failed
  ok=0`); `host-tests-current.json` fails against itself on the four failing
  scripts. README/LATENCY disclose this, but the committed forward baselines
  cannot be used as gates until tests are green and artifacts regenerated.
- `latency-current.json` `meta.harnessArgs` includes
  `/tmp/opencode/latency-current-full.json`; `build-loop-current.json` includes
  `/home/matt/tools/m2/go/bin/go`; both exceed the card 028 requirement that no
  paths leak into committed results. Baseline provenance also records worker
  commit `61ebd84fa` / `gitStatus: dirty` rather than the merged clean commit.
- `perf-gate.mjs` hardening gaps: latency scenario compatibility checks skip
  `mode`/`syntax`/`watcher`/`load`/`code`/`injected_inputs` when omitted from
  current; `checkTestSuite` trusts `cur.ok` only if present and ignores
  `cur.failures`; build-loop gate pass→fail only warns even where D12 gate
  thresholds are tighter than generic timing thresholds; structural/input
  count validation can be strengthened without changing the CLI contract.
- Todo 028's latency run was under shared-host load (loadavg start
  `4.69/31.28/22.60`), and no real-display (`--use-display`) table exists
  (no seat in the container) — keep headless-only labeling explicit and
  re-check loadavg metadata.

## Requirements

- Wait until 042 lands and main is green (041 already satisfied), then regenerate all forward
  artifacts on a clean, built checkout: `latency-current.json` (23 scenarios
  repeat 2, headless, loadavg start/end), `build-loop-current.json`,
  `host-tests-current.json` in a single reproducible runner invocation,
  `m5-perf-current.json`, and a reproducible `trich-test-suite/v1` summary.
- Make capture reproducible: add/commit a small generator or documented
  deterministic assembly command for combined test-suite timings (no
  temporary modified source copies; run the real `logic-go/test.sh`, host
  runner single invocation, m5/perf and m5/check and capture wall times and
  failure excerpts if any). Update `README.md`/`LATENCY.md` reproduction
  commands so they match what produced the committed JSON exactly.
- Remove path/toolchain-path leaks from committed result metadata where
  avoidable (sanitize `harnessArgs` output paths, toolchain paths, temp
  paths); keep machine/commit/load context. Record clean `gitHead`/`gitStatus`
  and exact merged commit provenance.
- Harden `perf-gate.mjs` and extend `perf-gate-selftest.mjs`: missing
  compatibility fields in current must fail structurally (or be schema-
  validated), test-suite `failures` must be checked structurally, structural
  input/digest schema validation must reject malformed/missing fields, and
  build-loop D12 gate pass→fail handling must be explicit (fail or documented
  warning with test coverage). Keep structural-first ordering, thresholds/env
  overrides, and non-integration with `make check`/hooks.
- Verify `perf-gate.mjs` passes baseline-vs-self for every committed forward
  artifact (latency digest, build-loop, host-tests, test-suite), and report
  selftest count/results. Document proposed budgets unchanged (028 already
  reported them to lead; do not silently weaken).

## Acceptance

- All regenerated result JSONs committed with `perf-gate` baseline-vs-self
  PASS for each supported kind; `perf-gate-selftest.mjs` PASS including new
  coverage; host/logic/m5 commands reproducible from README exactly.
- No typed fixture text, tokens, or unnecessary absolute paths in committed
  results; JSON provenance clean (commit, gitStatus, loadavg start/end,
  flags/geometry).
- Report branch/hash, files changed, commands/results, new selftest checks,
  any remaining environment limitations (real-display seat), residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-043"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-043-perf-baseline "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, and residual risks to the lead.
