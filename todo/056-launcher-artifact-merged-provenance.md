# 056 — Launcher artifacts: record provenance from a clean merged commit, not a dangling worker hash

Status: done — merged `7af2975bd` (2026-12-22; artifacts regenerated at merged commit `89f6584d3`; `check-launcher-provenance.mjs` + `trich-check.sh` PASS)
Priority: p2
Area: benchmark artifacts / provenance / launcher docs
Verified against: main `94099b7c0` (2026-12-22, includes merged todo 046)
Touches: `bench/{LAUNCHER.md,README.md,PROPOSED-BUDGETS.md}` and
`bench/results/launcher-029-{before,after}.json`; `bench/bench.mjs`
only if a small provenance/validation fix is needed. No host-wayland/logic-go
or launcher source changes expected.
Conflicts: bench docs/results coordinate additively with 043/033/046 and any
active launcher/bench card; preserve 029 fast-path/timing behavior and all
existing measurements/checks. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Goal

Make the committed launcher benchmark artifacts trace to an actual clean merged
commit on `main`, satisfying todo 046's acceptance requirement ("regenerate
from a clean merged checkout ... clean `gitHead`/`gitStatus` and exact merged
commit provenance") without dangling pre-rebase hashes.

## Current state (found reviewing todo 046 on `94099b7c0`)

- `bench/results/launcher-029-before.json` and
  `launcher-029-after.json` both record
  `meta.gitHead = 90e19ad3da590ba2e984ce8bc716a0543250a390` and
  `meta.gitStatus = "clean"`. `LAUNCHER.md` cites that same hash as the clean
  bench commit.
- `90e19ad3` is the worker's pre-rebase WIP commit (parent `d8e4f75c8`,
  message "expand launcher freshness audit ... (todo 046 WIP)"), not a commit
  reachable from `main`/`HEAD`. Its code tree matches merged `47543f347`/
  `d76f524b8` except for todo-card docs, but a fresh clone/main checkout does
  not contain that commit object; the provenance hash is therefore dangling and
  does not identify the merged revision that was tested/landed.
- Other 046 work looks good: results contain no absolute worktree/tool paths or
  runtime tokens, timestamps are ordered, `meta.launcherVariant`/section
  `config.launcher` distinguish baseline/current, and `bench.mjs` redacts/
  refuses secrets globally. Do not redo those.

## Requirements

- Re-run/capture `launcher-029-before.json` and `launcher-029-after.json`
  (same `bench.mjs launcher --runs 5 --warmup 1` command and documented
  baseline sandbox) from a clean checkout whose `meta.gitHead` is an actual
  merged commit reachable from `main` (or otherwise update the committed
  artifacts/metadata so their recorded commit is a reachable merged commit with
  clean status that contains the measured launcher/bench code), keeping
  before/after chronological, labeled `baseline-5df10771c` vs `current`, with
  no absolute paths/tokens and no fabricated measurements. If exact rerun
  numbers differ due to host noise, report the new numbers honestly and
  update LAUNCHER.md tables/budgets accordingly; do not silently reuse old
  numbers under a different hash.
- Update `LAUNCHER.md`/README provenance prose and any hashes to match the
  actual merged commit(s) and exact reproduction commands. Add/record a small
  validation (manual or bench check) that committed result `meta.gitHead` is
  reachable from the repo history and `meta.gitStatus` is clean, and that the
  measured tree matches that commit. Keep `bench.mjs launcher --runs 1 --warmup
  0` smoke/cleanup behavior working.
- Keep existing 029/046 accepted fixes intact: Makefile-derived host/service
  freshness coverage, benchmark secret redaction/refusal, launcher variant
  labeling, path sanitization, and all existing timing/check gates unchanged.

## Acceptance

- `git merge-base --is-ancestor <meta.gitHead> main` succeeds for both
  regenerated launcher result JSONs (or committed results clearly reference a
  reachable merged commit with clean status), timestamps/variants/path-free/
  token-free checks pass, and docs hashes/commands match.
- `node bench/bench.mjs launcher --runs 1 --warmup 0 --json <tmp>`
  runs/cleans up; `bin/trich-check.sh` PASS (or relevant
  focused section + note if full check already covered by 046); no leftover
  processes/temp dirs.
- Report branch/hash, files changed, exact commands/results, new provenance
  numbers, residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-056"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-056-launcher-provenance "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, and residual risks to the lead.
