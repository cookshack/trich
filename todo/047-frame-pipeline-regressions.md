# 047 — Frame-pipeline latency regressions and pipelined-buffer correctness coverage

Status: done 2026-12-24 — merged `efcb3f863` (full-pipeline latency A/B separation + fixes: busy-buffer missed-dirty union catch-up damage/parity, resize pending-callback teardown cancel/attribution + deterministic control-frame pending-callback hook, frame parity unverified sentinel/warnings, strongest 122/113/110/118 coverage incl intermediate per-attach PPM parity/transitions/ordering/no-spin/token checks; A/B and verdict/budgets in bench/LATENCY.md + host-wayland/README.md; lead gates after rebase+fix: focused 122/113/110/118 x2 PASS, full host check 76/76 PASS 32.9s; worker A/B focused 9 scenarios repeat 2 both orders with load/attribution separation)
Priority: p1
Area: host-wayland frame pacing / interactive latency / buffer sync tests
Verified against: main `4b8eb60d3` (2026-12-23; includes 030 `bc6c8be9d` and merged 089/090/091/093 test/bench baselines; active 036 host)
Touches: `host-wayland/{host_platform.c,host_render.c,host_latency.c,wayland-host.c,host_internal.h}`,
`host-wayland/tests/{122-frame-pacing.sh,113-render-hotpath.sh,110-interactive-latency.sh}`,
`host-wayland/README.md`, `bench/LATENCY.md` (additive
section). No logic-go production changes unless a measured narrow issue is
proven and coordinated.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 036 owns host `host_platform.c`/`host_render.c`/`host_latency.c`/`wayland-host.c`/`host_internal.h` (wait/clear or explicit split); bench/LATENCY edits coordinate with merged 091/093 baseline (doc-only, no benchmark card); tests/{122,113,110} overlap active 036 host tests/README if touched. **Doc-only coordination:** README. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Verify and resolve the todo 030 after-change latency regressions and close
correctness coverage gaps in the new two-in-flight frame/buffer pipeline. Todo
030 substantially improved small-file typing, but its own table shows large
worsening in scroll/Dir/cockpit windowed scenarios without a controlled
same-run A/B isolating the code delta from shared-host/service load and the
latency-attribution fix. Make the pipelined frame/buffer behavior provably
correct under rapid updates and leave an apples-to-apples latency comparison.

## Current state (from todo 030 review, `LATENCY.md` todo 030 section)

- `bench/LATENCY.md` / `host-wayland/README.md` report before vs after on the
  focused 9-scenario subset (`--repeat 2`, base `71b5ac494`, after = same main
  plus todo 030 patch):
  - typing-smallfile-legacy/windowed and typing-largefile-windowed improved
    sharply (e.g. typing-smallfile-windowed input→commit p95 64.4 → 29.1 ms,
    input→frame p95 92.3 → 50.0 ms).
  - **scroll-large-windowed regressed**: input→commit p50/p95/max
    73.5/90.5/90.5 → 179.5/245.5/245.5 ms; input→frame 106.3/117.9/117.9 →
    257.1/340.5/340.5 ms.
  - **dir-large-watcher-windowed regressed**: input→commit
    49.9/161.3/161.3 → 150.8/1085.6/1085.6 ms; input→frame 91.2/203.2/203.2
    → 382.9/1254.8/1254.8 ms.
  - **cockpit-edit-windowed regressed**: input→commit 60.7/106.0/123.0 →
    229.2/337.4/344.5 ms; input→frame 96.3/148.3/159.5 → 239.0/352.6/357.0 ms.
  - repeat-key-smallfile-windowed only modestly changed (commit p95 57.8 →
    45.9; frame p95 153.7 → 85.8; after still p50 63 ms frame).
  The doc attributes the regressions to "corrected attribution" and
  "service-bound/shared-host load" (focused repeat at loadavg 8.2 still
  reported after Dir 220/248, scroll 219/323, cockpit 446/463 ms p95), but
  there is no same-run before/after host binary comparison separating code
  changes from load/attribution. After `svc_total_ms` for scroll is also far
  above the 028 committed baseline (p50 86.2 vs 2.58 ms), so service/load vs
  host pipeline causality is unproven.
- Frame pipeline code added by 030: up to two in-flight `wl_surface.frame`
  callbacks with per-commit frame sequence, `host_present_ready()` gating on
  frame_pending < 2 and a free shm buffer, event-loop `timeout=0` only when a
  redraw can present, `ShmBuffer.pending_*` dirty-band catch-up for busy
  buffers, and per-row visible-assist hashing. `122-frame-pacing.sh` checks
  final saved file, final partial-vs-full PPM parity, input attribution fields,
  and token non-leak; it does **not** assert that two callbacks were actually
  in flight at once, inspect intermediate frames/PPMs during busy-buffer
  catch-up, or exercise resize/zoom/theme/split/overlay transitions while
  callbacks are pending. `113-render-hotpath.sh` added a typing partial-redraw
  count check.
- Todo 030 status records full `make -C host-wayland check` was not
  green because of a pre-existing `030-unified` failure tracked in 041/042;
  focused 122/113/110 twice + 118 PASS were reported.

## Requirements

- **Controlled A/B measurement:** on one clean built checkout and the same
  service binary/geometry/display, compare current main (post-030) with a
  pre-030 host binary (e.g. build `71b5ac494`/`0e56a72a1` host into a temp
  snapshot) in the same measurement window (`latency.mjs baseline --repeat 2`
  focused subset, ideally all 23 scenarios if time allows; record loadavg
  start/end and run order). Report p50/p95/max input→commit/frame plus the new
  breakdown fields and service CPU. Separate:
  (a) attribution-only differences from the `host_latency.c` fix (e.g. compare
  emitted metrics on the same old/new host), vs
  (b) real latency regressions from frame pipeline/buffer gating/pending copy/
  event-loop wait.
  If scroll/Dir/cockpit regressions are real, fix the host pipeline so those
  scenarios do not regress beyond noise while keeping the typing improvement;
  if they are proven service/load-only or attribution-only, document the
  evidence in `LATENCY.md`/`README.md` (do not leave the current table
  unexplained).
- **Pipelined-buffer correctness coverage:** strengthen `122-frame-pacing.sh`
  (and/or `113`/`110`) to:
  - prove two frame callbacks can be in flight together and that a busy
    buffer's missed dirty bands are caught up before its next attach (e.g.
    assert frame/input logs or add additive diagnostic counters/log if needed;
    intermediate-step PPM parity under `--ppm-step-dir` or repeated final
    checks, not only a single final frame);
  - cover rapid typing + scroll + resize/zoom/theme/split/overlay/prompt
    transitions with callbacks pending; assert no stale pixels (partial vs
    full PPM parity), no lost/duplicated/reordered inputs, exact saved bytes,
    no dropped inputs/frames, no token leak, and no zero-timeout spin/stall
    (measure/report host CPU/timeout behavior while blocked).
  - keep legacy/windowed and script/`present_sync`/async-scroll coverage
    intact; fix any bug the stronger tests expose (frame callback pool reuse,
    pending band merge/damage semantics, buffer release/null handling,
    resize during pending callbacks).
- Re-run affected host scripts (122/113/110/118) twice plus full
  `make -C host-wayland check` once after the 041/042 baseline
  repairs are green (or record exact remaining red-suite failures with
  excerpts); do not add tight wall-clock assertions to `make check`.
- Update docs/additive logs only; preserve protocols/PPM parity and canonical
  output. No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Same-window A/B table comparing pre-030 vs post-030 host (and before/after
  fix if changed) with load metadata, attribution separation, and explicit
  verdict/fix for scroll-large-windowed, dir-large-watcher-windowed,
  cockpit-edit-windowed, typing, repeat-key and code-stream.
- Strengthened 122/113/110 tests PASS (twice where timing/pipeline-sensitive);
  full host check PASS once or exact remaining pre-existing failures recorded;
  no stale-pixel/PPM, ordering, loss, frame-callback, or secret-leak
  failures.
- Report branch/hash, files changed, measurements, bugs found/fixed, proposed
  budget updates, and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-047"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-047-frame-pipeline "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, measurements/tests, and residual risks to the lead.
