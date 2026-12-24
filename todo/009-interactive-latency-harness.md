# 009 — Interactive latency harness + baseline budgets

Status: done — merged on main as `c77842c3b`.
Priority: p1
Area: host performance / measurement
Verified against: main `fb2c59069` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,README.md}` (or the
post-002 module files), `host-wayland/tests/*` if 001 landed, new
harness under `bench/` or `latency/`,
`bench/build-loop.mjs` (or equivalent), `bench/README.md`.
Conflicts: host-wayland.c/module + host tests; serialize with other
host-wayland cards; start after 001/002 so instrumentation is not rebased
across the mechanical split. Do not edit `LEDGER.md`, `STATUS.md`, or
`DECISIONS.md` (lead/owner records the budget).

## Goal

Interactive typing and Dir movement have no budget, no benchmark, and no
instrumentation. Existing startup/restore/open-edit-save numbers measure cold
frames or headless scripted service/scenario wall time, not the path from a
real key/Dir event through the service round trip, renderer, and compositor
frame. Add deterministic latency instrumentation + a headless benchmark and
capture a baseline for cards 010, 011, 012, and 025; keep it separate from D12
startup gates. Measure the real geometry (2000×1200 logical at scale 2 =
4000×2400 buffer, ~38 MiB) and the daily cockpit load (long Code transcripts
streaming agent deltas while editing a file or moving in Dir), not just a tiny
synthetic buffer with no other views.

## Current state (do not redo)

- `bench/bench.mjs` and `PROPOSED-BUDGETS.md` cover startup,
  restore, rebuild loop, host load, and headless scripted scenario time; the
  "interactive latency" entry in `BASELINE.md` only proposed startup inflation
  under host load.
- `host-wayland/wayland-host.c` has stage/startup marks (`mark`,
  `TRICH_STAGE_FILE`) and `service_render ... ms=` only when `--windowed-view`
  is negotiated, but no per-input timestamps.
- The real input path is `handle_key_event` / `host_apply_text_input` /
  `host_apply_key_seq` -> `host_send_apply_json` -> `host_pump_service(...,
  wait_idle=1)` for keys/text, and `host_send_window_request` for Dir/Code/
  semantic ops; rendering is `render_buffer` -> `present_frame` and frame
  pacing is `frame_done`/`redraw_if_needed`.
- Existing `--windowed-view` is opt-in; legacy v1 is the default in
  `bin/trich`. Measure both modes until 011 makes windowed the default.
- Known candidates this baseline must expose (do not fix them in 009):
  `host-wayland/Makefile` defaults `-O0`; `render_buffer` clears/redraws the
  whole surface and re-shapes/re-rasterizes each visible line/glyph every
  frame with no glyph cache; `present_frame` damages the full buffer;
  `host_log_service_view`/`info redraw` logging + `fflush(stdout)` runs on
  updates/frames; the service rebuilds all views (including full
  `buildExternalRows` for every Code view, even inactive/windowed tabs) on
  every snapshot; `handleExternalEvent` snapshots/publishes for every
  opencode SSE delta event; key/Dir requests use synchronous `wait_idle`
  round trips.
- Host logging is part of the real daily path (`host.log`); measure with the
  normal logs as shipped, and note log volume/flush cost (or measure a
  no-op/quiet comparison if the card adds a toggle) so 010 can remove real
  hot-path overhead without hiding it.

## Requirements

- Add monotonic host timing (a small ring/recorder, not stdout per event while
  measuring) that can emit compact machine-readable samples to a path or flag
  (choose stable option/log names; off by default so normal logs/tests/timing
  are unchanged). Never record typed text, file paths, option values, tokens,
  or secrets; record event kind/counts/seq and timings only.
- Record at least, per input item where applicable: input receive time
  (Wayland event or bench injection), service request/response time (and any
  dispatch queue wait), render start/end, present/commit time, and frame-done
  callback time if available. Derive: input→commit, input→presented frame
  (frame callback), render ms, service RTT, queue wait. Include mode
  (legacy/windowed), surface (editable/Dir), file/dir size class, and whether
  watcher/load is active.
- Add a deterministic benchmark driver that exercises the real interactive
  event loop/input path and frame pacing (not only synchronous script
  `present_sync` bypasses): typing burst and held/repeating key into an
  editable buffer (small file and ~1 MiB file), Dir `j`/`k` moves and
  `open`/`up`/`back` in a small dir and a ~5k-entry dir (including a large
  nested tree with watcher active), and scroll sanity. Run at a representative
  display geometry: 2000×1200 logical, output scale 2 (4000×2400 shm buffer);
  if headless Weston cannot configure scale 2, record the actual buffer/scale
  and still provide the owner real-display command at scale 2. Also include a
  smaller geometry for comparison if useful.
- Include the daily Cockpit load in the baseline: a generated external/Code
  view with a long transcript (e.g. 5k–20k rows / long tool output) plus an
  inactive Code/subagent tab, with streaming delta events
  (`session.text.delta`/`reasoning.delta`/`tool.input.delta` or equivalent
  fixture/mock events) arriving while typing in an editable file and moving in
  Dir. Measure both the background editing/Dir latency and the active Code view
  update lag/frame rate; also try a Code-stream-only run. This isolates the
  service snapshot/rebuild cost that card 025 targets from host render cost
  (010) and Dir cost (011).
- Record timing breakdown host-side and, where practical, service/process
  cost: input receive, queue/dispatch wait, service send→view-received
  (including host JSON parse/view update in `host_pump_service`), render
  start/end, present/commit, frame-done callback, and service CPU/RSS delta per
  scenario (e.g. `/proc/<pid>/stat`, bounded). Add optional `--no-syntax` /
  `--lexical-syntax` and legacy-vs-windowed comparisons for attribution; keep
  normal logs on as shipped for the primary baseline.
- Provide fixture creation in the harness (temp root under `/tmp/opencode` or
  `Os.tmpdir()`). Provide an owner real-display run command/log path (synthetic
  bench driver runnable on a real Wayland seat too) and record how to run it in
  the harness README; note that headless Weston numbers exclude compositor
  scanout/display variance.
- **Reproducible build-loop check (D12 gate):** add a committed pass/fail
  script (e.g. `bench/build-loop.mjs`) because the host/service
  rebuild budget currently has no automated check (`bench.mjs loop` reports
  numbers only; `m5`/`m4` gate runtime budgets; `syntax/acceptance_check.sh`
  gates only the syntax library). It must:
  - run in a temp copy/snapshot (do not touch worktree mtimes) and use the
    **actual default build flags/commands** the launcher uses (no `CFLAGS`/
    `OPT` overrides unless testing a specific comparison; capture compiler,
    commit, flags in JSON);
  - warm up once, then take median of 3 runs after 1 warmup (D12 protocol):
    incremental host rebuild after changing a representative host source module
    (`make -C host-wayland`, after 002 split; single-TU current main reports
    the same way), no-op host `make` (assert no compiler/linker ran and binary
    mtime unchanged), and incremental Go service rebuild (`make -C logic-go
    build` with warm GOCACHE after touching a non-test source). Also report a
    clean host build and clean parser-library/syntax build separately (D22
    allows clean cached parser builds to exceed 2 s; not part of the gate);
  - default gates to D12: host changed-module incremental median **≤2000 ms
    wall and ≤4000 ms CPU**, Go service incremental measured/reported (gate at
    the same 2 s/4 s unless lead/owner sets a separate anchor), no-op host
    make must not rebuild; allow explicit env/flag overrides for slow shared
    hosts (e.g. `TRICH_BUILD_LOOP_MAX_WALL_MS`/`_CPU_MS`, documented) and print
    measured wall/CPU/RSS + pass/fail; exit nonzero on violation; write JSON
    with metadata; document the command in `bench/README.md` for the lead's
    post-merge/gate (do not add timing-flaky assertions to every `make check`).
  - Record the current-main baseline honestly (current single-TU `-O0` host
    object compile has been measured around ~9 s wall/CPU on this container,
    far over the recorded STATUS figures; the check should expose that, and
    002/010 must make it pass with real default flags, not hide it).
- Propose (do not silently gate/change D12) interactive budgets in the report
  and harness summary: e.g. input→commit p95 ≤ 4 ms / p99 ≤ 8 ms, render p95
  ≤ 4 ms, input→frame-callback p95 ≤ one 60 Hz frame (16.7 ms) / p99 ≤ 25 ms,
  no dropped or duplicated input, same class for Dir moves. Keep cold/warm/
  restore budgets reported separately and unchanged.
- Capture a baseline JSON/digest (commit, mode, machine class, p50/p95/max,
  sample counts) suitable for lead to record in STATUS; do not add flaky
  wall-clock gates to `make check` that fail on slow shared hosts — structural
  assertions (samples complete, no dropped input, stable repeat) pass in CI;
  timing report is informational until the lead ratifies gates.

## Acceptance

- Headless-Weston harness runs repeatably (at least two runs) and emits the
  baseline digest; verify counts match injected events and no dropped input.
- Instrumentation is additive/off by default; existing `make -C
  host-wayland check` (or split tests) passes and logs/PPMs are
  unchanged when the latency option is off.
- Build-loop check runs repeatably (two runs), exits nonzero when a budget is
  breached, passes `--json` with metadata, and confirms the no-op `make` does
  no rebuild; report current-main baseline (expected over D12 on current
  single-TU host) and the exact command for 010/lead gate. It must be
  compatible with 002's split module layout (host changed-module rebuild is
  the gated case) and must not fail merely because clean optimized/parser
  builds take longer than incremental.
- Report exact commands, harness path, sample baseline table, build/run
  conditions, owner real-display command, and any observed stalls (e.g.
  service wait, render ms, host parse/log cost, service CPU during Code delta
  streaming, watcher conflicts). Rank the measured contributors for 010
  (render/build/log), 011 (Dir payload/rebuild), 012 (sync input/conflict), and
  025 (service snapshot/external Code rebuild/publish) with numbers where
  possible; if a workload cannot be driven deterministically in headless
  Weston, keep it as an owner real-display recipe and say so.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-009"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-009-latency-harness "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. If 001/002 have not landed, coordinate with
  the lead first (instrumentation edits to wayland-host.c conflict).
- Commit one trich commit (or host instrumentation + harness/docs commits
  if clearly ordered); report branch, hash, tests/results, baseline numbers,
  and residual risks.
