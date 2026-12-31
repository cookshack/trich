# Service responsiveness before/after evidence (todo 049)

Compact, reproducible measurement record for todo 031's service responsiveness
work plus todo 049's coverage and large-`@home` async path. All numbers below
are from the same host/filesystem, same probe scripts, sequential runs, two
samples per commit. No work paths, home paths, tokens, or secrets appear in this
document.

## Commits, build, and host context

- **Before (pre-031 baseline):** commit `a75084445` (parent of the todo 031
  code commits; lacks 031-only `dir_async` lifecycle fields).
- **After (measurement source):** commit `1696985a1` (merged `main`; its
  `trich` Go sources, `Makefile`, and JS check scripts are
  byte-identical to the measured source tree for the numbers below). The
  evidence document itself was
  added by docs commit `54dfb5ca3` (merged `main`, child of `1696985a1`);
  docs-only commits do not change the measured binary.
- **Build flags (both):** `PATH=<Go 1.27.5 toolchain>:$PATH make -C
  trich build`, producing `.build/trich-service` with
  `GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go build -ldflags "-X
  trich.BuildKey=..." -o .build/trich-service ./cmd/trich-service`
  (baseline uses its `main.buildKey` symbol).
- **Host context:** Linux `7.0.0-48-generic` x86_64, 8 logical CPUs, Go
  `1.27.5`, `/tmp/opencode` on the container overlay filesystem. 1-minute host
  load average during the sequential measurement window was `2.55`-`3.76`
  (shared host, not CPU-isolated).
- **Probe sample counts:** `service-responsive-check.mjs --bench`: 2 runs per
  commit, 5 samples per Dir action per run, 3.0 s idle soak per run for both the
  large flat root and the deep tree, 2400 stream deltas per run, 20,000-line
  large-file probe per run. `snapshot-hotpath-check.mjs --bench`: 2 runs per
  commit, default 5000 burst deltas per run.

## Reproducible commands

```sh
(
set -euo pipefail
# Run from the repo root; both checkouts are pinned to reachable main commits.
BASE=a75084445
AFTER=1696985a1
BASE_WT=${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-049-baseline-$BASE
AFTER_WT=${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-049-after-$AFTER
GO_BIN=/path/to/go1.27.5/bin

git -C /path/to/trich worktree add --detach "$BASE_WT" "$BASE"
git -C /path/to/trich worktree add --detach "$AFTER_WT" "$AFTER"
PATH="$GO_BIN:$PATH" make -C "$BASE_WT/trich" build
PATH="$GO_BIN:$PATH" make -C "$AFTER_WT/trich" build
BASE_BIN="$BASE_WT/logic-go/.build/trich-service"
AFTER_BIN="$AFTER_WT/logic-go/.build/trich-service"

# Repeat each command twice for the 2-run sample pairs in this document.
node "$AFTER_WT/logic-go/service-responsive-check.mjs" "$BASE_BIN" --bench
node "$AFTER_WT/logic-go/service-responsive-check.mjs" "$AFTER_BIN" --bench
node "$AFTER_WT/logic-go/snapshot-hotpath-check.mjs" "$BASE_BIN" --bench
node "$AFTER_WT/logic-go/snapshot-hotpath-check.mjs" "$AFTER_BIN" --bench
)
```

`--bench` runs the same probes without the new-assertion gates and does not
require 031-only `dir_async` lifecycle fields, so the pre-031 binary is
baseline-compatible. `service-responsive-check.mjs` uses fixed
`@home`-independent temp workspaces under `/tmp/opencode` and removes them on
exit; its metrics contain counts/bytes/timings only.

## 1. Large-Dir per-action latency and concurrent loop stall

`service-responsive-check.mjs --bench`: 4500-file flat root (plus 1500-file
`big` dir) with a windowed v2 subscription, live Code SSE stream and an
editable buffer. Each request is pipelined with a concurrent typing request
(`apply type`), except `open` (large `open-dir` reloads via visibility flag)
where the open replaces focus so the concurrent probe is `lifecycle status`.
`stall_max_ms` is the max latency of that concurrent typing/status request; all
actions also ran while the Code stream was live. Values are milliseconds
(before run1/run2 -> after run1/run2).

| Action | p50 before | p50 after | max before | max after | stall max before | stall max after |
|---|---:|---:|---:|---:|---:|---:|
| open | 109.1 / 121.7 | 157.6 / 210.8 | 156.1 / 144.4 | 258.0 / 358.4 | 156.4 / 145.0 | 2.3 / 17.3 |
| up | 182.1 / 142.4 | 156.3 / 199.5 | 247.7 / 242.0 | 296.8 / 282.5 | 254.6 / 244.6 | 4.2 / 5.3 |
| back | 148.7 / 124.0 | 146.1 / 142.6 | 174.2 / 158.4 | 262.6 / 233.2 | 174.9 / 159.4 | 3.7 / 2.2 |
| refresh | 134.8 / 139.9 | 94.4 / 73.9 | 187.0 / 194.0 | 145.0 / 114.4 | 187.7 / 194.7 | 2.0 / 1.5 |
| move | 1.0 / 1.0 | 1.0 / 0.8 | 1.5 / 1.8 | 1.2 / 1.0 | 2.3 / 2.5 | 2.0 / 1.5 |
| select | 1.1 / 1.4 | 1.1 / 0.8 | 1.3 / 1.7 | 7.1 / 1.5 | 2.0 / 3.7 | 7.7 / 2.1 |

Aggregate / pending-phase probes:

| Probe | Before | After |
|---|---|---|
| initial large `open-dir` ms | 89.0 / 82.9 | 75.8 / 104.5 |
| aggregate nav p50 / max ms | 125.9–121.3 / 247.7–242.0 | 113.5–114.4 / 358.4–296.8 |
| concurrent typing p50 / max ms | 126.8–116.6 / 254.6–244.6 | 1.6–1.5 / 7.7–5.3 |
| pending refresh+move nav ms | 113.1 / 111.7 | 73.5 / 71.7 |
| paused typing behind pending read ms | 114.7 / 113.3 | 2.0 / 1.3 |
| paused lifecycle status ms | 114.1 / 113.0 | 0.9 / 0.8 |

The asynchronous path still waits for the complete listing before responding,
so per-action read completion latency is similar (noisy host; refresh and
pending nav are lower). The blocking difference is the service-loop stall:
typing and lifecycle status drop from ~112–255 ms behind synchronous reads to
~1–8 ms while large reads are pending. `move`/`select` are in-memory cursor ops
in both cases.

## 2. Watcher idle no-change soaks (flat root and deep tree)

3.0 s idle soak each, default 300 ms watcher interval, no file changes, one
subscriber counting published events. Before -> after (run1/run2):

| Soak metric | Flat root before | Flat root after | Deep tree before | Deep tree after |
|---|---:|---:|---:|---:|
| tree shape | 4500 files at root | 4500 files at root | 40x10x100 = 40000 files | 40x10x100 = 40000 files |
| soak ms | 3001 / 3000 | 3000 / 3001 | 3003 / 3002 | 3003 / 3003 |
| full scans during soak | 3 / 3 | 2 / 1 | 0 / 0 | 0 / 0 |
| quick checks during soak | 10 / 10 | 0 / 1 | 10 / 10 | 10 / 10 |
| full-scan time ms during soak | 142.3 / 120.5 | 75.0 / 91.9 | 0 / 0 | 0 / 0 |
| quick-check time ms during soak | 319.4 / 330.6 | 0 / 34.9 | 3.3 / 4.3 | 3.8 / 3.4 |
| last full-scan ms | — | — | 265.9 / 271.4 | 274.7 / 263.8 |
| full scans total / entries | — | — | 1 / 40441 | 1 / 40441 |
| service CPU ms / % | 650 / 21.7; 610 / 20.3 | 160 / 5.3; 210 / 7.0 | 0 / 0; 0 / 0 | 0 / 0; 0 / 0 |
| RSS MiB | 21.4 / 21.9 | 21.4 / 19.5 | 14.5 / 14.7 | 14.4 / 14.2 |
| published events (churn) | 0 / 0 | 0 / 0 | 0 / 0 | 0 / 0 |

Neither the baseline nor the current binary published any event during an unchanged soak.
The flat large root shows the 031 quick-poll throttling and idle backoff:
after reduces idle full scans to 1-2 (from 3) and quick checks to 0-1 (from
10), with ~4x lower idle CPU; full-scan cost remains ~75-92 ms. On the deep
tree the top level has only 40 directory entries, so both versions keep cheap
quick polls (10 in 3 s, ~0.3-0.4 ms each) and both defer the next 40k-entry
full walk beyond the 3 s window after the ~264-275 ms baseline scan (0 full
scans during the soak, 1 total including baseline, 40441 entries; CPU tick
granularity reports 0 ms). File-watcher soak bounds on current were also
satisfied: 4 scans, 4 paths statted, 0 publishes, last scan <=0.15 ms.

## 3. Long-transcript Code burst (`snapshot-hotpath-check.mjs --bench`)

5000 SSE deltas on an active long transcript (plus 200 active deltas in the
second phase); before -> after (run1/run2):

| Metric | Before | After |
|---|---:|---:|
| deltas | 5000 / 5000 | 5000 / 5000 |
| burst ms | 289 / 359 | 436 / 301 |
| burst CPU ms | 600 / 640 | 950 / 640 |
| coalesced update events / total | 50 / 64; 50 / 64 | 50 / 64; 50 / 64 |
| burst event payload bytes | 9,952,607 / 9,857,327 | 9,711,355 / 9,697,369 |
| active burst ms / CPU ms | 28 / 40; 22 / 40 | 27 / 40; 33 / 60 |
| active publishes | 3 / 3 | 3 / 3 |
| active event payload bytes | 678,641 / 678,641 | 678,641 / 678,335 |
| RSS MiB | 21.4 / 22.9 | 23.2 / 24.8 |
| typing/Dir max request ms | 28 / 67 | 45 / 26 |

Coalescing (50 publishes, ratio 100), active publishes (3), final window line
counts (5203 lines, 26 window lines) and payload bytes are effectively
unchanged; burst timing/CPU/RSS are noisy on the shared host.

## 4. Concurrent stream phase and large-file window

From `service-responsive-check.mjs --bench` (2400 stream deltas interleaved
with all Dir/typing probes); before -> after (run1/run2):

| Metric | Before | After |
|---|---:|---:|
| stream phase ms | 3133 / 2943 | 3361 / 3470 |
| service CPU ms / % of wall | 6220 / 198.5; 5750 / 195.4 | 6400 / 190.4; 6830 / 196.8 |
| RSS MiB | 23.2 / 22.2 | 20.6 / 19.6 |
| published events | 105 / 103 | 215 / 255 |
| payload bytes | 4,422,669 / 4,254,872 | 7,353,834 / 9,341,488 |
| 20k-line file open ms | 4.1 / 4.1 | 5.8 / 4.5 |
| pipelined view-range loop stall ms | 4.5 / 4.6 | 6.1 / 5.0 |
| open response bytes | 52,623 / 52,623 | 52,624 / 52,624 |

The large-file response remains a bounded window (~52 KiB for 20k lines) with
no loop stall regression (both ~4-6 ms). The concurrent stream phase publishes
more/shorter updates after 031 because the service loop is no longer blocked by
synchronous Dir reads, so more SSE deltas are serviced during the same window;
per-event view payloads remain bounded by the windowed view. The dedicated
long-transcript bench above confirms coalescing/payload bounds are unchanged.

## 5. Code thinking toggle surgical cache refresh

`code-config action=thinking` used to drop the entire external-view render
cache, forcing the next snapshot to recount/re-render every part (including
Markdown parse/render for historical assistant messages) on the serialized
service loop. It now refreshes only reasoning/tool blocks; unaffected blocks
stay cached. Probe: synthesized 320-part rich transcript (80 user + 80 Markdown
text + 80 reasoning + 80 tool calls), cycling full/mid/zen and re-syncing the
light cache; 3 runs:

```sh
cd logic-go
go test . -run '^$' -bench '^BenchmarkCodeThinkingToggleFullTranscript$' -benchmem -count=3
```

| Path | ms/op (3 runs) | B/op | allocs/op |
|---|---:|---:|---:|
| old whole-cache invalidation | 3.55 / 5.54 / 3.68 | 2,595,010–2,597,835 | 13,903–13,904 |
| surgical thinking refresh | 0.084 / 0.093 / 0.105 | 21,266–21,269 | 415 |

The path also leaves user/text/Markdown block row pointers and part
generations untouched across full/mid/zen switches while matching a fresh
cold rebuild row-for-row; per-row tool/instructions/compaction detail toggles
now touch only their own part.

## 6. Streaming Markdown + multi-buffer snapshot pass (M8-T32)

Wrapped streaming rows now append only the changed tail logical line; large
live Markdown (>4 KiB assistant text) renders incremental plain wrapped rows
until finalized at `text.ended`/idle/busy transition. Parsed Markdown and latest
rendered results cache per part by text + width; unchanged Code views skip the
O(parts) `syncPartBlocks` walk via a parts revision; preview/open-file scans
cache by content revision; host queued `code-config thinking` ops coalesce to
the latest requested mode.

Go benchmark on 8 unchanged 300-part Code views (3 runs):
`go test . -run '^$' -bench '^BenchmarkEnsureRenderUnchangedCodeViews$'
-benchmem -count=3`: forced all-part resync 28.1–28.3 µs/op -> parts-revision
fast path 18.1–20.0 µs/op.

Extended `snapshot-hotpath-check.mjs` now adds a third live streaming-Markdown
Code buffer beside the heavy selected transcript and background stream
(`node snapshot-hotpath-check.mjs logic-go/.build/trich-service`):
`streaming_md_ms=9–10`, `streaming_md_cpu_ms=0–10`, `streaming_md_lines=273`,
`heavy_stream_ms=994–1014`, `heavy_stream_cpu_ms=110–160`,
`heavy_scroll_p50_ms=2`, `heavy_scroll_max_ms=3–4`, `rss_mb=33.1`; PASS.

## 7. Deep-row / preview / tail-hash / width-cache pass (M8-T33)

`findRowIndexByID` now resolves `part:<partID>[:suffix]` IDs through the part
index (longest prefix, colon-containing IDs included) and checks only the
matching block instead of scanning all blocks. `firstAndLastMessages` scans
from transcript ends; `externalTailHash` replaces per-view `externalTailKey`
string construction; Markdown caches the parsed AST plus up to 3 recent
rendered widths per part.

Go benchmarks:
- `BenchmarkFindRowIndexDeepSelection` (2000-part transcript, deep selected
  row): old linear scan 373.7–398.4 µs/op, 2001 allocs/op, 48,024 B/op ->
  part-index fast path 408.6–459.3 ns/op, 2 allocs/op, 48 B/op (~850× faster).
- `BenchmarkEnsureRenderUnchangedCodeViews` (8 unchanged 300-part Code views,
  previous pass 28.1–28.3 µs/op): now 0.86 µs/op, 0 allocs/op (~32× overall;
  forced all-part resync with the new tail hash 3.4–4.0 µs/op).
- `snapshot-hotpath-check.mjs` PASS: `streaming_md_ms=8`,
  `streaming_md_cpu_ms=10`, `heavy_stream_cpu_ms=140`, `heavy_scroll_p50_ms=2`,
  `heavy_scroll_max_ms=2`, `rss_mb=33.0`.

## 8. Coalesced async resize + duplicate event skip (M8-T37)

Host service `resize` applies now use the ordered async input queue with
latest-wins coalescing (one in-flight resize + latest queued) instead of a
blocking `host_input_barrier` + synchronous service reflow wait on every
configure/zoom step; the response carries the reflowed schema-2 view and
schedules redraw. Windowed window-origin apply/code-row/code-config responses
that already include the view skip echoing the same full snapshot as a second
update event to the same connection, while other subscribers still receive it.

Coverage/evidence: new `TestWindowedWindowApplySkipsDuplicateOwnEvent`, full
`go test .` PASS, `snapshot-hotpath-check.mjs` PASS (`streaming_md_ms=10`,
`streaming_md_cpu_ms=0`, `heavy_stream_ms=995`, `heavy_stream_cpu_ms=140`,
`heavy_scroll_p50_ms=2`, `heavy_scroll_max_ms=3`, `rss_mb=32.4`); host
`020-service-client`, `071` zoom, `073` commands, `113-render-hotpath`
(real-callback resize/zoom partial/full parity), `118-input-pipeline`,
`121-pane-resize`, and `122-frame-pacing` PASS.

## Residual limits

- Shared container host with load average ~2.5-3.8 on 8 CPUs; single sample
  pair per commit, wall-clock timings, no CPU pinning or cgroup isolation.
- `open` per-action uses a `lifecycle status` concurrent probe because large
  `open-dir` changes focus away from the editable buffer; all other actions
  use concurrent typing while the Code stream is live.
- Deep-tree soak measures idle behavior over 3 s only; its full-walk cost is
  measured in the baseline scan before the soak because both versions idle-back
  the next 40k-entry full walk past 3 s. Process CPU from `/proc/<pid>/stat` has
  10 ms tick granularity, so the deep idle soak reports 0 CPU ms.
- Large `@home` async behavior is covered by Go unit test
  `TestDirAsyncLargeHomeOpenRefreshResponsiveAndConfined` rather than the
  end-to-end JS timing probe (single large HOME listing read through the shared
  worker path with pending typing/status, alias validation and shutdown
  checks).
- The concurrent stream phase in `service-responsive-check` counts all
  subscriber events during the stream+nav window (including typing updates),
  so its publish/payload counts are not directly comparable to the dedicated
  coalescing bench's burst counters.
