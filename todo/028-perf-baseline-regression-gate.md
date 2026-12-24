# 028 — Performance baseline refresh + regression gate

Status: done — merged `e507b04cf` (2026-12-22; baseline/comparator committed; post-split baseline failures recorded here were fixed in `9249443a1`)
Priority: p0
Area: performance measurement / maintenance
Verified against: main `5df10771c` (2026-12-22)
Touches: `bench/{latency.mjs,README.md,LATENCY.md,BASELINE.md}` and
new committed result JSON/digest files under `bench/results/`; new
`bench/perf-gate.mjs` (or equivalent comparator) and any small
bench-only helpers. No host-wayland or logic-go source changes.
Conflicts: bench/docs only; parallel-safe with host and logic-go cards. Do not
edit `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`; report proposed budgets and
findings to the lead for recording.

## Goal

Give the team one current, reproducible performance picture of `main` after the
interactive-latency workstream (009–012, 025) and the later cockpit merges, and
make future regressions visible without adding tight wall-clock gates to
`make check`. Today `bench/LATENCY.md` has the pre-optimisation baseline plus
separate 010/012 focused runs; there is no full current-main run, no
post-011/025 live latency table, and no automated comparator against a
committed baseline. Proposed interactive budgets from 009 (input→commit p95
≤4 ms, input→frame p95 ≤16.7 ms) were never ratified and are already below
what 010 measured on small-file typing (input→commit p50/p95 14.7/27.7 ms,
input→frame 39.3/62.2 ms).

## Current state (on main `5df10771c`)

- `bench/latency.mjs` supports the full 23-scenario matrix (`baseline
  --repeat 2 --json PATH`), focused `--only`, `--use-display`, and records
  queue/service/render/commit/frame timings, conflicts/retries, service CPU/RSS
  and structural invariants. The committed `latency-baseline.json` is from
  `61cfdf5e3` (before 010/011/012/025).
- `bench/results/render-hotpath-010.md` and the 012 section in
  `bench/LATENCY.md` have partial post-change numbers, captured on a loaded
  shared host with different subsets; they are not a combined current-main
  baseline.
- `bench/build-loop.mjs` exists and reports host/Go incremental builds and
  no-op make; `LATENCY.md` documents that the Go changed-file rebuild fails the
  D12 gate (single `package main`). Host incremental passes (~1–1.8 s at
  `-O1`), clean host ~12–16 s, syntax archive clean build reported separately.
- `m5/perf.mjs` enforces cold/warm/restore service/frame budgets only. There is
  no automated regression comparison for interactive latency, build-loop
  timings, or full test-suite wall time.
- `host-wayland/tests/run.sh` already accepts `--json PATH` (per-script wall
  ms/status); `logic-go/test.sh` prints stage names but not per-stage timings;
  `m5/check.mjs` runs its stages sequentially.

## Requirements

- Re-measure current `main` cleanly, separately and with machine/host load
  metadata:
  - Full interactive latency matrix with `--repeat 2` (`baseline`), committing
    a new compact digest JSON (e.g. `results/latency-current.json`) and a
    human summary in `bench/LATENCY.md` with before/after tables
    (009 baseline → 010 → current) for the main scenarios: typing small/large
    legacy/windowed, repeat-key, scroll-large, Dir small and
    large-watcher legacy/windowed, cockpit edit/dir with streaming, and
    code-stream-only. Include per-input-group breakdown (queue, svc RTT,
    svc_view, render, input→commit, input→frame) and conflict/retry counts.
  - Run the owner real-display recipe (`--use-display`) if a display is
    available, or leave the exact command and note the headless-only result;
    never mix headless and real-seat numbers in one table.
  - Run `bench/build-loop.mjs` and commit its current JSON/digest; report host
    changed-module, no-op make, Go changed-file (pass/fail), clean host and
    clean syntax timings with the captured flags.
  - Record current full host-suite timing (`make -C host-wayland check` or the
    runner with `--json`, including top-level scripts) and `logic-go/test.sh`
    wall time, plus `m5/perf.mjs` and/or full `m5/check.mjs` wall time as
    available. Put the raw numbers in `bench/LATENCY.md` or a linked result
    digest; keep this card's scope to measurement/reporting.
- Improve the harness only where needed for a trustworthy baseline:
  - If `latency.mjs` output lacks a needed aggregate (e.g. legacy vs windowed
    per-action Dir split or launcher timing), add it additively without
    changing the default JSON schema incompatibly.
  - Ensure no typed text/file names/paths/tokens leak into committed results;
    keep existing structural checks (injected counts, dropped inputs/frames,
    conflicts/retries, mode/geometry).
- Add a committed, documented regression comparator (e.g.
  `node bench/perf-gate.mjs --baseline <committed-json> --current
  <new-json>`) that:
  - compares compatible latency/build/test summaries,
  - fails on structural regressions first (failed scenarios, dropped input or
    frames, count mismatch, missing views, errors/timeouts) and on timing
    regressions beyond generous configurable thresholds (environment/flag
    overrides for slow/shared hosts),
  - reports p50/p95/max deltas per scenario/metric and writes a compact JSON
    summary; returns nonzero on failure,
  - is **not** called from `make check` or normal commit hooks; document it as
    a milestone/lead-gate/opt-in command.
- Propose realistic interactive budgets for the lead/owner based on the
  measured current-main numbers, explicitly separating unavoidable Wayland
  frame pacing/vsync from avoidable CPU/service work. Record proposed budgets
  and any scenario that still violates the 009 proposed budgets (or explain
  why budgets should change); do not silently weaken them in docs.
- Update `bench/README.md` with the new baseline artifact, comparator usage,
  thresholds/overrides, and the current-main measurement commands.

## Acceptance

- Current-main latency matrix runs all 23 scenarios PASS (repeat 2), with
  committed result JSON and summary table in `bench/LATENCY.md`; focused
  scenarios report p50/p95/p99/max and breakdowns.
- `node bench/build-loop.mjs --json <path>` result recorded with
  actual flags; host pass/no-op status and Go pass/fail called out accurately.
- Host-suite JSON/timing baseline and logic-go/m5 wall timing recorded; exact
  commands and load context included in the report.
- New comparator self-test/check: passes against its own baseline, fails
  clearly on a synthetic structural failure and on a synthetic large timing
  regression, honors threshold override; output includes per-metric deltas.
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits; report proposed budgets and
  any host/environment limitations to the lead.
- Report branch/hash, files changed, exact commands/results, result paths, and
  residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-028"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-028-perf-baseline "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes (documentation/bench scripts/results) with
  the task id in the commit message; report branch, hash, commands/results,
  and proposed budgets to the lead.
