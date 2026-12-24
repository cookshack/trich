# 010 — Host renderer hot path (report)

Branch `agent/trich-todo-010-1797871263`, based on main `8af9a5e55`.
Stages committed separately: (a) optimized default build + quiet hot logging +
invisible-update redraw skip, (b) glyph/display/shaped-run caches, (c) dirty-row
partial redraw + double-buffer canvas sync + tests/docs.

## Build (D12 build-loop gate)

Exact command:

```
node bench/build-loop.mjs --json bench/results/render-hotpath-010-buildloop.json
```

- Default flags: `CFLAGS ?= -O1`, `CORE_CFLAGS ?= -O1 -std=c11 -Wall -Wextra`
  (captured verbatim in JSON `commands.host_compile` /
  `meta.flags.host`). Host + slice modules compile warning-free under
  `-O1 -Wall -Wextra`; fixed optimized-build warnings:
  `host_commands.c` `-Wrestrict` provider copy, `host_platform.c` and
  `host_prompts.c` `-Wformat-truncation` bounded copies.
- `host_input.c` changed-module incremental: **median 1010 ms wall / 930 ms CPU**
  (runs 1060/930, 980/920, 1010/940) — **PASS** (≤2000/≤4000).
  `host_render.c` probe after cache split: **1785 ms wall / 1695 ms CPU**
  (runs 1800, 1770) — **PASS**.
- No-op host `make`: **PASS** (no compiler/linker, binary/tree unchanged).
- Clean host build (informational): 12.54 s wall / 11.66 s CPU (build-loop), own
  timed `make clean && make -j1`: 16.00 s wall / 14.82 s user, 0 warnings;
  clean syntax archive (informational): 17.21 s wall / 16.07 s CPU.
- Go service `views.go` incremental: **4020 ms wall / 16710 ms CPU — FAIL**,
  pre-existing baseline documented in `LATENCY.md` (logic-go is one large
  `package main`; baseline 6.7–8.2 s wall / 20–22 s CPU). No Go/logic-go files
  were changed by this card; not waived in the script.

## Renderer caches and memory

- Glyph alpha masks: keyed by font size px + glyph id, dense cover masks,
  LRU/clock eviction; cap **4096 entries / 16 MiB**; `FT_PIXEL_MODE_MONO` and
  gray both normalized to exact 0..255 cover, tinted at blit time; cleared on
  `shape_text` (zoom/font/scale changes) and on failure restore.
- Display expansion cache: expanded tabs/controls/UTF-8 text + source cluster
  map keyed by source line bytes; cap **2048 entries / 4 MiB**; content keyed,
  cleared on font/scale invalidation and process cleanup.
- Shaped-run cache: HarfBuzz glyph infos + positions keyed by run bytes; cap
  **4096 entries / 16 MiB**; cleared on `shape_text`/font/scale changes.
- Dirty-redraw backbuffer: one canvas of `w*h*4` (38.4 MiB at 4000×2400),
  persistent scene row keys (~64 uint64 rows); resize/free lifecycle tied to
  shm buffers. Measured host max RSS on a 4000×2400 core first frame:
  baseline **44,972 KB** (one touched shm buffer) vs hot-path **120,240 KB**
  (canvas + both shm buffers synced for double-buffer correctness + caches).
- Ink accounting kept per scanline and recomputed to full-frame `ink_pixels`,
  `buffer_ink_pixels` and bboxes; partial vs forced-full redraw logs match.

## Latency / render measurements (009 harness, scale 2 4000×2400)

Before: `bench/results/latency-baseline.json` (normal logs, repeat 2,
shared-host loadavg ~6–9). After: `render-hotpath-010-latency.json`
(`baseline --repeat 1`, default quiet-log path / harness passes `--quiet-log`),
23/23 scenarios PASS. Values p50 / p95 / max ms (after includes cache + partial
damage + `-O1` + quiet logging; before included full redraw + `-O0` + verbose
logs):

| Scenario | mode | before render | after render | before input→commit | after input→commit | before input→frame | after input→frame |
|---|---|---|---|---|---|---|---|
| typing-smallfile-legacy | legacy | 89.94 / 110.67 / 110.67 | 0.63 / 0.84 / 23.26 | 113.54 / 144.93 / 167.16 | 14.69 / 27.71 / 38.65 | 151.98 / 192.60 / 227.69 | 39.31 / 62.24 / 63.31 |
| typing-smallfile-windowed | windowed | 83.78 / 105.24 / 119.14 | 0.74 / 1.09 / 23.23 | 105.19 / 140.54 / 165.22 | 13.44 / 28.72 / 40.24 | 139.95 / 183.72 / 218.24 | 37.66 / 63.84 / 64.73 |
| typing-largefile-legacy | legacy | 140.03 / 192.53 / 225.84 | 2.06 / 2.62 / 27.40 | 263.28 / 474.11 / 632.86 | 32.81 / 66.13 / 74.26 | 395.93 / 712.21 / 895.35 | 82.33 / 127.70 / 157.36 |
| typing-largefile-windowed | windowed | 115.02 / 140.00 / 140.53 | 1.63 / 2.54 / 32.51 | 133.77 / 159.82 / 169.05 | 14.77 / 34.70 / 35.43 | 165.19 / 200.29 / 207.58 | 38.45 / 58.41 / 67.61 |
| repeat-key-smallfile-legacy | legacy | 58.77 / 67.40 / 67.40 | 0.63 / 26.20 / 26.20 | 63.65 / 71.04 / 71.04 | 8.66 / 28.05 / 28.05 | 92.10 / 99.95 / 99.95 | 61.79 / 68.38 / 68.38 |
| scroll-large-legacy | legacy | 169.57 / 206.39 / 206.39 | 29.74 / 46.51 / 46.51 | 459.82 / 673.10 / 673.10 | 114.42 / 138.05 / 138.05 | 719.58 / 1019.70 / 1019.70 | 206.72 / 226.93 / 226.93 |
| scroll-large-windowed | windowed | 178.48 / 382.83 / 382.83 | 25.79 / 32.55 / 32.55 | 232.50 / 432.46 / 432.46 | 51.04 / 64.97 / 64.97 | 265.81 / 473.69 / 473.69 | 76.58 / 90.24 / 90.24 |
| dir-small-legacy | legacy | 48.19 / 62.37 / 62.37 | 17.85 / 18.33 / 18.33 | 71.63 / 139.92 / 139.92 | 28.91 / 63.60 / 63.60 | 109.59 / 179.91 / 179.91 | 56.95 / 82.61 / 82.61 |
| dir-large-watcher-windowed | windowed | 86.32 / 105.05 / 105.05 | 20.88 / 32.15 / 32.15 | 345.86 / 633.83 / 633.83 | 143.12 / 194.25 / 194.25 | 604.38 / 881.63 / 881.63 | 251.36 / 308.61 / 308.61 |
| cockpit-edit-windowed (streaming Code) | windowed | 62.22 / 76.12 / 120.75 | 18.02 / 32.44 / 32.44 | 116.70 / 570.59 / 614.40 | 58.04 / 224.51 / 235.99 | 423.40 / 940.58 / 970.66 | 124.51 / 359.17 / 374.20 |
| typing-smallfile-1024-legacy | legacy | 15.37 / 24.66 / 27.93 | 0.61 / 0.69 / 4.23 | 26.34 / 53.36 / 735.15 | 14.78 / 25.85 / 25.96 | 38.74 / 735.85 / 750.52 | 41.98 / 53.04 / 53.56 |

- Host-side `svc_view_ms` (view update log/scroll parse path) dropped from
  0.11/0.14 to 0.02/0.03 ms p50/p95 on typing-smallfile and from 0.11/2.04 to
  0.02/0.03 on cockpit-edit-windowed; verbose `service_view` dump/log overhead
  is suppressed by `--quiet-log`. Service RTT is still dominated by service-side
  snapshot/Dir work (cards 011/025) and shared-host load differences.
- Streaming long-transcript workload `code-stream-only-windowed`: service CPU
  2.31 s / 14 external frames after vs 4.95 s / 59 frames in the noisy baseline;
  frames are fewer because inactive/unseen transcript deltas no longer force
  present (byte-identical visible step PPMs verified), not from service changes
  (no logic-go edits).
- Quiet vs normal logs, same binary/conditions (typing-smallfile-legacy):
  render p95 0.84 vs 1.18 ms, input→commit p95 27.71 vs 30.90 ms; normal path
  still emits the original log formats by default.
- Recorded `cockpit-edit-windowed` conflicts (33) and `cockpit-dir-windowed`
  (41) remain the pre-existing service conflict policy (card 012), untouched.

## PPM parity evidence

- Baseline binaries (pre-change main) vs new on six representative fixtures:
  byte-identical PPMs for core dark/light, wide/tabs/emoji/combining/tsu shrug,
  `--no-syntax`, `open-edit-save.scn`, `search-forward.scn`.
- Service script typing/cursor/scroll/Dir/theme/zoom/prompt: 30 step PPMs from
  dirty partial redraw are byte-identical to `--full-redraw`, and partial vs
  full `info redraw` ink/bbox/line accounting is identical
  (`tests/113-render-hotpath.sh`, run twice PASS).
- Service baseline binary vs new on 10 rapid typing/cursor step PPMs:
  byte-identical.

## Tests (final tree, commit after docs)

- `tests/113-render-hotpath.sh`: PASS twice (partial vs full 30 steps, quiet
  core/service PPM parity + log suppression).
- Full headless suite with `--jobs 3`: all selected tests PASS except known
  baseline `093-gutter.sh` (same pre-existing `active_line` mismatch after
  vertical scroll noted in task); remaining 31 scripts after it (including
  `113`) run separately and all PASS (50 total covered, 49 pass + baseline 093
  fail).
- `test-keys.sh`, `test-editops.sh`, `test-saveas.sh`, `test-buffer-keys.sh`,
  `test-clipboard.sh`: all PASS.
- `./bin/trich-check.sh`: ALL PASS.

## Residual notes / risks

- Modal host prompts/overlays/special views and core-only views use full
  redraw (safe, PPM-verified); service pane updates (typing/cursor/Dir/scroll/
  Code/status/modeline/focus/tab) use dirty-row partial damage. One very large
  source line can temporarily exceed the expansion cache cap for its single
  entry (bounded by line size; evicted next).
- Shared-host load makes absolute timings noisy; build-loop Go gate remains the
  documented pre-existing single-package failure. Re-run owner real-display
  latency recipe from `bench/LATENCY.md` for real-seat scanout numbers.
