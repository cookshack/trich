# 010 — Host renderer hot path: optimized build, glyph/shaped-line caches, dirty redraw

Status: done — merged on main as `8ada2314a`.
Priority: p1
Area: host performance / rendering
Verified against: main `fb2c59069` (2026-12-21)
Touches: `host-wayland/` render/platform modules
(`host_render.c`, `host_platform.c`, etc. after 002; `wayland-host.c` before
002), `host-wayland/Makefile`, `host-wayland/tests/*`
and/or `test-headless.sh`/`test-keys.sh`, `host-wayland/README.md`
(short note only), `README.md` only if needed.
Conflicts: host-wayland only; serialize with other host-wayland cards
(009/011/012 host parts). Depends on 001/002 for module ownership (if not
landed, coordinate with lead; do not rebase a renderer rewrite across the
split). Do not edit `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.

## Goal

Make every steady-state frame cheap on a real scale-2 display: typing, cursor
movement, Dir movement, scrolling, and Code updates should not pay for clearing
and re-rendering the entire window, nor for rasterizing every glyph from
scratch on every frame. No visual/output/log/contract behavior change.

## Current state (on main `fc3fa2530`)

- `host-wayland/Makefile` defaults `CFLAGS ?= -O0` and `CORE_CFLAGS ?= -O0`;
  `bin/trich` runs plain `make -C host-wayland`, so unless the
  user exports CFLAGS the daily host is compiled unoptimized. The split (002)
  is a chance to optimize compile time without keeping runtime at `-O0`.
- `render_buffer()` calls `fill_pixels32()` over the entire shm buffer every
  frame, then `draw_service_panes`/`draw_buffer_rows`/cursor/overlays/status/
  controls. It does not track dirty rows/rects.
- `present_frame()` attaches the full buffer and calls
  `wl_surface_damage_buffer(surface, 0, 0, b->w, b->h)` (or full
  `wl_surface_damage`) every frame. Two shm buffers rotate via `pick_buffer`.
- `draw_text_run_ex()`/`draw_text_run()` call HarfBuzz `hb_shape` for each run
  on each frame, then per glyph call `FT_Load_Glyph(face, glyph_id,
  FT_LOAD_RENDER)` and blend each bitmap pixel with `buf_blend`; there is no
  glyph bitmap/atlas cache or shaped-line cache. `draw_expanded_line()`
  allocates expanded display text/maps with malloc/free per visible line per
  frame (`expand_line`/`expand_line_ex`, tab/wide-char expansion, syntax span
  cluster mapping). Tree-sitter/lexical syntax spans are already cached
  separately (`host_ts_*`, `syntax_fetch_line`, `host_syntax_*`).
- Ink counters (`ink_pixels`, `buffer_ink_pixels`, bbox) and `service_render`
  logs are consumed by existing PPM/ink tests; preserve their semantics.
- Build measurement on main `e7c4e028f`/`fb2c59069` (single TU `wayland-host.c`,
  container gcc): compiling just the host object takes roughly 9.4 s at `-O0`,
  15 s at `-O1`, 24 s at `-O2`; `-O1`/`-O2` also surface existing
  `-Wformat-truncation` warnings under `-Wall -Wextra`. A host-only incremental
  rebuild is therefore already expensive before 002 splits the file;
  coordinate/land 002 and use per-module objects/cached builds so runtime
  optimization does not make the dev loop worse. Do not change default CFLAGS
  before the split without reporting/owning the launcher freshness rebuild
  cost.
- There is currently **no automated D12 rebuild-budget gate**: `bench.mjs
  loop` only reports wall/CPU/RSS; `m5/perf.mjs`/`m4/check.mjs` enforce runtime
  cold/warm/restore budgets, not build; `syntax/acceptance_check.sh` enforces
  only the parser library build budgets; launcher timing checks only the
  up-to-date `build_host` skip. Card 009 adds the committed
  `bench/build-loop.mjs` pass/fail check (actual default flags,
  temp copy, median of 3 after warmup, D12 wall/CPU thresholds); this card must
  pass it with the optimized default build and not merely report timings.
- Other host-side hot-path costs visible in the code and to be measured by 009:
  `present_frame` prints `info redraw ...` and calls `fflush(stdout)` every
  frame; `host_pump_service` calls `host_log_service_view`, which prints
  multiple `service_*` lines (including pane/listing/entry fields) on every
  view update; `service-client.c` parses every response/event JSON with generic
  allocations; `host_pump_service` sets `redraw_needed = 1` on any view update
  even when the visible active pane/cursor/status content did not change (e.g.
  a watcher publish for an inactive Dir/Code view). Measure these with 009 and
  fold real costs into this card when material.

## Requirements

- **Optimized runtime build:** make the daily/runtime host build optimized
  (`-O1`/`-O2` or equivalent) after 002's module split, while keeping the
  incremental host rebuild budget reasonable (D12 incremental ≤2 s wall / ≤4 s
  CPU; report clean and incremental times, including launcher `make` path).
  The single-TU build above cannot hit that at `-O2`; use the split modules /
  per-file objects, parallel/ccache-free make as already allowed, or an
  appropriate smaller flag set. Do not leave the daily runtime at `-O0` just to
  protect the dev loop; do not regress the launcher's freshness/rebuild
  behaviour. Keep the syntax library link, generated Wayland protocol files,
  and `-lpthread` intact. Handle optimized-build warnings explicitly (fix or
  suppress the existing `-Wformat-truncation` noise with evidence; report the
  flag/warning delta rather than silently accepting new warnings). **Gate:**
  the default optimized host/service build must pass 009's
  `bench/build-loop.mjs` check with its D12 incremental thresholds (host
  changed-module rebuild ≤2.0 s wall / ≤4.0 s CPU, no-op make does no work,
  Go incremental measured/pass; clean host/parser builds reported separately);
  if it fails, fix module granularity/flags/caching rather than waiving the
  budget or switching the daily host back to `-O0`. Keep the check's metadata
  capturing actual default flags and report JSON results.
- **Glyph bitmap cache/atlas:** cache rasterized glyph bitmaps as bounded alpha
  masks keyed by face/font, pixel size/scale, glyph id (handle
  grayscale/mono bitmap modes, subpixel/offsets, wide/combining/cluster mapping
  and `clip_*` regions); tint with the current theme/syntax color at blit time.
  Invalidate on zoom/font/scale changes; bound cache entries/bytes and report
  memory cap/RSS. Preserve exact glyph positions and PPM pixels.
- **Shaped-line/display cache:** avoid re-shaping/re-expanding unchanged lines
  every frame where safe: cache shaped glyph runs / expanded display text and
  source-byte cluster maps keyed by content/line revision + syntax spans +
  language/theme/scroll/slice inputs; invalidate correctly on edits, cursor/
  selection/theme/syntax/scroll changes, prompts/overlays, Code/Dir lines, and
  zoom. Avoid per-line malloc/free churn on the steady path with reusable
  bounded scratch buffers. Keep syntax cache behavior intact.
- **Dirty redraw + partial damage:** track changed rows/rects for cursor moves,
  typing, Dir selection, focus/pane/tab changes, status/modeline changes,
  prompts, scroll, etc.; only clear/redraw dirty regions where valid and use
  partial `wl_surface_damage_buffer` rects instead of full-surface damage.
  Full redraw remains for resize/zoom/theme/font/initial frame/full repaint.
  **Double-buffer correctness is required:** both rotating shm buffers must
  contain valid pixels in every region not damaged on their next attach (track
  per-buffer content/dirty state or maintain a copied backbuffer); verify rapid
  typing, scrolling, theme/zoom, split/pane changes, and overlays never show
  stale rows. Preserve ink/bbox accounting for logs/tests (or update tests
  deliberately with evidence and keep additive diagnostics).
- **Hot-path logging/parse/update overhead:** if 009 shows material cost, add
  an opt-in quiet/batched host logging mode (or guard/remove redundant verbose
  hot logs) used by the daily/bench path, while preserving default log formats
  and contents that existing tests parse (or update tests/README together with
  evidence). Avoid `fflush(stdout)` per frame/update when quiet unless tests
  need it. Profile and optimize `host_pump_service`/`service-client.c` view
  parsing/update allocation if it is a measurable slice (e.g. avoid reparsing
  unchanged metadata or redundant allocations); coordinate any view-payload
  shape changes with 011/025. Skip `redraw_needed`/present entirely when a view
  update cannot change the visible output (compare active pane window rows/
  cursor/status/chrome/overlays or use an explicit dirty signal) so watcher/
  inactive-view updates do not force periodic full redraws.
- Preserve pixel-exact output for existing PPM tests/representative frames
  (dark/light, syntax, editable/Dir/Code, prompts/overlays), keep log formats
  additive/stable, and do not regress cold/warm/restore startup budgets (report
  cold first frame separately as D9 requires).
- Stage the work into independently verifiable commits where practical:
  (a) optimized build + measured logging/parse/update fixes, (b) glyph/display/
  shaped-line caches, (c) dirty-row/partial-damage rendering with double-buffer
  correctness. If a stage cannot preserve PPM parity or is too risky, land the
  safe stages and report the remaining stage/patch separately for lead
  scheduling rather than bundling a fragile rewrite.
- Measure with the 009 harness (or equivalent if 009 is not yet merged):
  report before/after input→commit/frame p50/p95/max at scale 2, render ms,
  host parse/log overhead where relevant, CPU/RSS, build times, and PPM parity
  evidence; include the long-Code-transcript/streaming background workload so
  renderer work is not credited with service-side gains from 025.

## Acceptance

- `make -C host-wayland check` (or 001's split test scripts)
  passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern) including `test-keys.sh`, `test-editops.sh`,
  `test-saveas.sh`, `test-buffer-keys.sh`, `test-clipboard.sh` as applicable;
  `./bin/trich-check.sh` still passes.
- PPM byte parity on representative existing fixtures (or documented only
  intentional differences; rendering output must not change).
- 009-style measurements show a clear reduction in render time and
  input→present latency on typing + Dir moves + scroll; owner real-display
  check run if possible.
- **Build-loop gate passes:** run 009's `node bench/build-loop.mjs
  --json <path>` (or its documented equivalent) with the actual optimized
  default build: changed-module incremental host rebuild median within D12
  wall/CPU, no-op `make` performs no compile/link, Go service incremental
  result reported/pass; include JSON/metadata, clean build times, warnings
  handled, and the exact command. If 009 has not landed yet, coordinate/wait
  for its check (or add the same check here) rather than merging optimized
  defaults with only an ad-hoc timing report.
- Report branch/hash, file/module changes, flags/build timings, cache bounds,
  tests/results, measurement table, and residual risks (e.g. scale-2/zoom,
  wide chars/fallback fonts, ambiguity).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-010"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-010-host-renderer "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Confirm with the lead that host-wayland is
  quiescent for your host changes and rebase on 001/002 if they land first.
- Commit one trich commit (or clearly ordered renderer + build/docs/bench
  commits); report branch, hash, tests/results, measurements, and risks.
