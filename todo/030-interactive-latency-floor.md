# 030 — Interactive latency floor: profile and cut remaining input→commit/frame gap

Status: done — merged `bc6c8be9d` (2026-12-22; focused 122/113/110 twice + 118 PASS; full host check blocked by pre-existing 030-unified red-suite failure tracked in 041/042)
Priority: p1
Area: host performance / input pipeline / frame pacing
Verified against: main `5df10771c` (2026-12-22)
Touches: `host-wayland/{wayland-host.c,host_input.c,host_input_queue.c,host_latency.c,host_render.c,service-client.c,host_internal.h}`,
host `tests/` feature scripts and `README.md`; `bench/latency.mjs`
only additively if new breakdown fields are needed.
Conflicts: host-wayland serialize with any other host-wayland card; logic-go
only if a measured service-side issue requires a narrow change (coordinate
with 031/032). Do not edit `LEDGER.md`, `STATUS.md`, `DECISIONS.md`.

## Goal

Explain and reduce the remaining interactive latency after renderer hot-path
work (010). On 010 measurements, small-file typing render is under 1 ms p95
and service RTT is a few ms, yet input→commit p50/p95 was still 14.7/27.7 ms
and input→frame 39.3/62.2 ms; scroll-large-windowed was ~65 ms p95 commit /
33 ms p95 render; cockpit streaming stayed high before 011/012/025 and 012's
focused sample showed windowed cockpit edit p95 input→commit/frame ~79/113 ms
(legacy queue waits were much worse). Some of that may be Wayland frame
pacing/vsync, but the split between unavoidable refresh alignment and
avoidable host work/queueing is not known. Profile the gap and implement safe
reductions while preserving frame pacing correctness, PPM parity, and input
ordering.

## Current state (do not redo)

- 009 instrumentation (`--latency-samples`, `--latency-bench`) records per
  input: receive, request send/queue wait, service send→response/view, render
  start/end, commit, frame-done callback; `host_latency.c` emits JSONL;
  `bench/latency.mjs` drives real event-loop scenarios at scale 2.
- 010 added `-O1` default, quiet hot logging, glyph/display/shaped caches,
  dirty-row partial redraw, double-buffer sync, and visual-hash redraw skip.
- 012 added ordered non-blocking input queue + bounded conflict retry/rebased
  conflicts and bounded view-only conflict responses; `host_input_queue.c`
  still has a synchronous `host_input_sync_apply()` path for script/
  non-eligible paths. `redraw_if_needed()` only calls `present_frame()` when
  `!h->frame_pending`; `event_loop()` computes poll timeout and calls
  `host_dispatch()`, then `host_input_post_pump()`, `host_scroll_flush()`,
  `redraw_if_needed()`.
- 011/025 added Dir/view caches, windowed listing bounds, Code snapshot
  caches/coalescing; 011 made windowed view the default launcher path.
- Do not redo renderer caches/partial redraw (010), input conflict queue (012),
  or service view caches/coalescing (011/025). Focus on the host/event-loop
  latency floor and any narrow measured service-side blocker.

## Requirements

- **Attribute the gap first:** extend additive latency samples (off by
  default; no text/path/secret values) or add focused profiling to split each
  input's time into:
  - input receive→dispatch/send (host queue/pipeline wait),
  - service RTT and host view parse/apply (`svc_view_ms`),
  - response→redraw start (event-loop wakeup, `frame_pending` wait,
    compositor/config/scroll work),
  - render vs commit vs frame callback.
  Measure at least: typing-smallfile-windowed (and legacy for comparison),
  typing-largefile-windowed, repeat-key, scroll-large-windowed,
  dir-large-watcher-windowed, cockpit-edit-windowed and
  code-stream-only-windowed, using `bench/latency.mjs` on current main. Report
  whether remaining input→commit/frame latency is dominated by vsync/frame
  callback wait, polling/wakeup delay, dispatch ordering, service work, or
  redraw. Use the same harness before/after; keep structural checks green.
- **Cut avoidable latency in the host pipeline:** based on the profile, make
  safe targeted improvements, for example:
  - ensure service fd readability wakes the event loop immediately and input
    queued while a response is in flight dispatches on the same loop turn
    without unwanted poll/sleep delays;
  - review `frame_pending` / frame-callback gating and double-buffer safety:
    only wait when required by Wayland/compositor pacing; avoid adding extra
    frame periods or stale partial-redraw risk; verify rapid typing/scroll,
    double-buffer rotation, resize/zoom/theme/split/overlay transitions;
  - avoid redundant per-input work (e.g. repeated outcome/visual hashing,
    view logging/flush in normal path where it is material, redundant
    alloc/parse in `service-client.c` or input formatting) only when measured;
  - if consecutive plain key/text events can be sent in one ordered pipeline
    turn safely without changing undo grouping/mode/prompt/conflict semantics,
    consider it; otherwise report why not. Do not weaken ordered conflict
    retry or legacy v1 behavior.
  - If a host fix needs a small service adjustment (e.g. response shape or
    dispatch ordering), coordinate with 031/032 and add tests/docs rather than
    widening scope.
- Keep `--async-scroll`, script mode, prompts/commands/save/quit barriers,
  restore/attach, and `--no-syntax`/windowed/legacy behavior correct. Preserve
  PPM byte parity and all existing log contracts (additive logs only).
- Add focused regression coverage in a host feature test (e.g.
  `113-render-hotpath.sh`, `110-interactive-latency.sh`, or a new feature
  script) for any new ordering/wakeup/frame-pacing behavior and for no lost/
  duplicated input under rapid typing/scroll. Do not add tight wall-clock
  assertions to default `make check`.

## Acceptance

- Before/after measurement table from `bench/latency.mjs` (p50/p95/max for
  input→commit and input→frame, plus queue/svc/render/frame-wait breakdown),
  including typing, scroll, large Dir watcher, and cockpit streaming windowed;
  note legacy deltas if measured and any shared-host noise.
- Affected host feature script(s) PASS twice; full
  `make -C host-wayland check` once PASS (or record any known
  environment flake with evidence); `tests/110-interactive-latency.sh` and
  `113-render-hotpath.sh` structural/PPM checks PASS; no token/secret leak.
- Report what fraction of remaining latency is unavoidable frame pacing vs
  fixed overhead, proposed realistic p95 budgets (input→commit and
  input→frame), any residual risk or follow-up, branch/hash/files changed.
- No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-030"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-030-latency-floor "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, measurements/tests, and any protocol/frame-pacing
  note to the lead.
