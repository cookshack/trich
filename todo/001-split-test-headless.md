# 001 — Split `test-headless.sh` into feature scripts + fast host test runner

Status: done — merged on main as `e4f52b34a` (split host feature tests + runner).
Priority: p1
Area: test refactor / test speed
Verified against: main `8e1708e33` (2026-12-21)
Touches: `host-wayland/test-headless.sh`, new
`host-wayland/tests/*`, `host-wayland/Makefile`,
`host-wayland/README.md` (short note only)
Conflicts: requires host-wayland quiescent; do not run while any host-wayland
worker is editing `test-headless.sh`; do not edit `wayland-host.c`.

## Goal

`host-wayland/test-headless.sh` is 22.5k lines / ~975 KB and every
host task appends to it, making parallel host work conflict-prone and full
feedback slow; it also has no per-section timing, so a slow/hung section is
invisible until a long `timeout` expires. Split it into focused feature scripts
with shared setup helpers and a small runner that supports filtering, per-script
timeouts, timing output, JSON summaries, and bounded parallel execution. This is
the prerequisite for the host-card test pattern in `todo/README.md` (focused
scripts per merge, full suite once per round/landing). Preserve all assertions
and the existing command surface.

## Requirements

- Extract common setup/helpers (`set -eu`, `SCRIPT_DIR`/`ROOT`/`BIN`,
  `TMP`/runtime dirs, weston lifecycle, cleanup/trap, `require_stage`,
  `check_ppm_ink`, shared `fail`/`req`/log assertion helpers) into
  `tests/lib.sh` or equivalent. Keep all signal cleanup and the ability to run
  the suite standalone and from `make check`.
- Move top-level sections into separate scripts under `tests/` by feature/area
  (e.g. `tests/10-core-host.sh`, `20-service-client.sh`, `30-unified.sh`,
  `40-restore.sh`, `50-m5.sh`, `60-m6.sh`, `70-m7.sh`, `80-m8-ui.sh`,
  `90-yn-prompt.sh`; exact split is yours, but one script per cohesive feature
  group and no single moved script over ~2-3k lines where practical). Heavy
  stress sections (e.g. 10 MiB/200k-line runs) may live in a clearly named
  slow/stress script so a documented fast subset can skip them; default/full
  runs must still include every assertion.
- Keep `test-headless.sh` as a thin aggregator that runs the moved scripts in
  deterministic order so every existing direct invocation (`./test-headless.sh`)
  still runs the whole suite and fails on the first failure with its output.
  `make check` must still run the full suite (including the other existing
  `test-*.sh` scripts unchanged).
- **Runner/filter interface:** each feature script runs standalone; the
  aggregator supports `--list`, `--only <script|prefix>` (repeatable or
  comma-separated), and a documented fast-subset option (e.g. `--fast` excludes
  only tagged slow/stress scripts; default remains full). Every selected script
  is invoked via the shared runner with its own temp/runtime dirs and cleanup;
  filtered runs fail clearly on unknown names and print which scripts ran/skipped.
  Document exact usage in README and keep `./test-headless.sh` no-args = full.
- **Per-script timeout + timing:** run each feature script under a bounded
  timeout (default e.g. 120 s, env/flag overridable such as
  `TRICH_HOST_TEST_TIMEOUT`/`--timeout`, generous enough for slow shared hosts)
  so a hang cannot consume unbounded time; timeout failure names the script and
  preserves its log. Print per-script wall ms (and total, slowest-first summary)
  and support `--json PATH` with script name/status/wall_ms/exit code for
  baselines and lead gates. Do not add tight wall-clock pass/fail assertions to
  default `make check` (host-load flakiness); timing is recorded/reported for
  the lead's gate and regression tracking. Report the current full-suite
  baseline (and slowest scripts) from your run.
- **Bounded parallel execution:** make scripts self-contained enough that
  `--jobs N` (documented, env/f flag, default 1 for `make check`; lead/round
  can use 2–3 within the 3-job host-load budget) runs independent feature
  scripts concurrently with no shared mutable TMP/socket/fixture/process-name
  collisions; each script has its own temp dir/runtime/Weston/cleanup. Verify
  `--jobs 1` and `--jobs 2` (or 3) assert the same set and pass without
  interference or stray weston/service processes; fail aggregate on first
  failure with clear attribution. If any script cannot safely run in parallel,
  mark it serial/`fast=false` explicitly rather than silently dropping it.
- Do not change what the tests assert or the way they invoke the host; this is
  a move/extract plus runner capabilities. Keep log names, PPM checks, temp
  dirs, and cleanup behavior equivalent. If a helper needs arguments, pass paths
  explicitly. You may consolidate duplicated Node/PPM helper invocations only
  when assertion equivalence is proven; otherwise note slow sections for a
  follow-up.
- Make sure grep-based token-leak checks still cover the same output files;
  scripts must not share a mutable `TMP` in a way that hides files from cleanup
  or leaves stale servers behind.
- Update the top of `test-headless.sh` and a short README note listing the new
  layout, runner flags, timeout env var, JSON output, and parallel/slow-subset
  guidance.

## Acceptance

- `bash -n` (or `sh -n` for POSIX scripts) passes on every touched/new script.
- Count the existing `test: PASS ...` assertions before and after; every
  assertion must still run (record before/after totals in your report), and
  filtered runs report exact selected/skipped counts.
- `make -C host-wayland check` passes once after 001, and
  `./host-wayland/test-headless.sh` passes standalone from the
  host-wayland directory; record per-script wall times, total time, slowest
  scripts, and compare with the earlier recorded host-check baseline (~9.7 s
  in `out/m5-canonical-final.out` before recent growth; report actual current
  number).
- Verify `--list`, `--only <one feature script>`, `--json PATH`, a bounded
  timeout failure path (without waiting the full default), and `--jobs 2` (or
  3) parity if implemented; no stray weston/service processes or temp dirs
  remain after each run.
- Report before/after line counts of `test-headless.sh`, the new file list,
  assertion counts, runner interface, timing JSON/baseline, and exact
  commands/results.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-001"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-001-test-split "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Keep changes inside the touched paths above. Commit one native-only commit
  (runner addition may be a second clearly ordered commit) and report branch,
  commit hash, commands/results, assertion counts, per-script timing baseline,
  and any timing difference.
